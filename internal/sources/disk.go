//go:build linux

package sources

import (
	"bufio"
	"context"
	"log"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"stats-api/internal/metrics"
)

const sectorSize = 512

// Whole devices only: partitions (sda1, nvme0n1p1) repeat their parent's
// sectors and would double-count. xvd* is Xen/EC2, mmcblk* is eMMC/SD.
var physicalDiskRegex = regexp.MustCompile(`^(sd[a-z]+|nvme\d+n\d+|vd[a-z]+|xvd[a-z]+|mmcblk\d+)$`)

// DiskSource collects filesystem usage and physical-disk I/O throughput.
type DiskSource struct {
	procPath  string
	mountPath string

	percent   *metrics.VariableMetric
	used      *metrics.VariableMetric
	readRate  *metrics.VariableMetric
	writeRate *metrics.VariableMetric
	read1m    *metrics.VariableMetric
	write1m   *metrics.VariableMetric

	samplesPerMinute int
	intervalSeconds  float64

	clock        func() time.Time // overridable in tests
	readTracker  rateTracker
	writeTracker rateTracker
}

// NewDiskSource registers disk metrics. Total capacity is read once up front.
func NewDiskSource(reg *metrics.Registry, procPath, mountPath string) *DiskSource {
	interval := reg.Config().Interval.Seconds()
	s := &DiskSource{
		procPath:         procPath,
		mountPath:        mountPath,
		intervalSeconds:  interval,
		samplesPerMinute: int(math.Round(60 / interval)),
		clock:            time.Now,
		readTracker:      rateTracker{name: "disk/io/read_rate", fallback: interval},
		writeTracker:     rateTracker{name: "disk/io/write_rate", fallback: interval},
	}
	if s.samplesPerMinute < 1 {
		s.samplesPerMinute = 1
	}

	s.percent = reg.NewVariable("disk/percent", metrics.ValueTypePercent, &metrics.Range{0, 100}).
		WithDescription("Filesystem usage percentage")
	s.used = reg.NewVariable("disk/used", metrics.ValueTypeBytes, nil).
		WithDescription("Used disk space")
	s.readRate = reg.NewVariable("disk/io/read_rate", metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Disk read throughput")
	s.writeRate = reg.NewVariable("disk/io/write_rate", metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Disk write throughput")
	s.read1m = reg.NewVariable("disk/io/read_1m", metrics.ValueTypeBytes, nil).
		WithDescription("Bytes read over the last 60 seconds")
	s.write1m = reg.NewVariable("disk/io/write_1m", metrics.ValueTypeBytes, nil).
		WithDescription("Bytes written over the last 60 seconds")

	// Capacity is a constant, so a failed statfs here would freeze a made-up 0
	// into the response for the process's lifetime. Leave it unregistered
	// instead: absent says "unknown", 0 says "this filesystem has no capacity".
	var stat syscall.Statfs_t
	if err := syscall.Statfs(mountPath, &stat); err != nil {
		log.Printf("disk: cannot statfs %s (%v); disk/total will not be reported", mountPath, err)
		return s
	}
	reg.NewConstant("disk/total", float64(stat.Blocks*uint64(stat.Bsize)), metrics.ValueTypeBytes, nil).
		WithDescription("Total disk capacity")

	return s
}

func (s *DiskSource) Update(ctx context.Context) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(s.mountPath, &stat); err != nil {
		return err
	}
	total := stat.Blocks * uint64(stat.Bsize)
	used := total - stat.Bfree*uint64(stat.Bsize)
	if total > 0 {
		s.percent.UpdateValue(float64(used) / float64(total) * 100)
		s.used.UpdateValue(float64(used))
	}

	return s.updateIO()
}

func (s *DiskSource) updateIO() error {
	f, err := os.Open(s.procPath + "/diskstats")
	if err != nil {
		return err
	}
	defer f.Close()

	var totalRead, totalWrite uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 14 || !physicalDiskRegex.MatchString(fields[2]) {
			continue
		}
		sectorsRead, _ := strconv.ParseUint(fields[5], 10, 64)
		sectorsWritten, _ := strconv.ParseUint(fields[9], 10, 64)
		totalRead += sectorsRead * sectorSize
		totalWrite += sectorsWritten * sectorSize
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	// Bytes over the last minute: sum of recent per-second rates scaled by the
	// interval, derived from the rate metric's own history.
	now := s.clock()
	if v, ok := s.readTracker.rate(totalRead, now); ok {
		s.readRate.UpdateValue(v)
		s.read1m.UpdateValue(s.readRate.RecentSum(s.samplesPerMinute) * s.intervalSeconds)
	}
	if v, ok := s.writeTracker.rate(totalWrite, now); ok {
		s.writeRate.UpdateValue(v)
		s.write1m.UpdateValue(s.writeRate.RecentSum(s.samplesPerMinute) * s.intervalSeconds)
	}
	return nil
}

func (s *DiskSource) Close() error { return nil }
