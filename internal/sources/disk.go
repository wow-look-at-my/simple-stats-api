//go:build linux

package sources

import (
	"bufio"
	"context"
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

var physicalDiskRegex = regexp.MustCompile(`^(sd[a-z]+|nvme\d+n\d+|vd[a-z]+)$`)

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

	clock               func() time.Time // overridable in tests
	prevRead, prevWrite uint64
	lastIO              time.Time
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

	var total uint64
	if stat := (syscall.Statfs_t{}); syscall.Statfs(mountPath, &stat) == nil {
		total = stat.Blocks * uint64(stat.Bsize)
	}
	reg.NewConstant("disk/total", float64(total), metrics.ValueTypeBytes, nil).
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

	now := s.clock()
	if !s.lastIO.IsZero() {
		elapsed := now.Sub(s.lastIO).Seconds()
		if elapsed <= 0 {
			elapsed = s.intervalSeconds
		}
		s.readRate.UpdateValue(float64(totalRead-s.prevRead) / elapsed)
		s.writeRate.UpdateValue(float64(totalWrite-s.prevWrite) / elapsed)

		// Bytes over the last minute: sum of recent per-second rates scaled by
		// the interval, derived from the rate metric's own history.
		s.read1m.UpdateValue(s.readRate.RecentSum(s.samplesPerMinute) * s.intervalSeconds)
		s.write1m.UpdateValue(s.writeRate.RecentSum(s.samplesPerMinute) * s.intervalSeconds)
	}
	s.prevRead, s.prevWrite, s.lastIO = totalRead, totalWrite, now
	return nil
}

func (s *DiskSource) Close() error { return nil }
