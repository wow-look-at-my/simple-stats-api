//go:build linux

package sources

import (
	"bufio"
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"stats-api/internal/metrics"
)

const (
	sectorSize       = 512
	samplesPerMinute = 60
)

var physicalDiskRegex = regexp.MustCompile(`^(sd[a-z]+|nvme\d+n\d+|vd[a-z]+)$`)

// DiskSource collects disk usage and I/O metrics
type DiskSource struct {
	procPath    string
	mountPath   string
	percent     *metrics.VariableMetric
	used        *metrics.VariableMetric
	totalMetric *metrics.ConstantMetric
	readRate    *metrics.VariableMetric
	writeRate   *metrics.VariableMetric
	read1m      *metrics.VariableMetric
	write1m     *metrics.VariableMetric

	prevRead    uint64
	prevWrite   uint64
	readDeltas  []float64
	writeDeltas []float64
}

// NewDiskSource creates a new disk source
func NewDiskSource(procPath, mountPath string) *DiskSource {
	s := &DiskSource{
		procPath:    procPath,
		mountPath:   mountPath,
		readDeltas:  make([]float64, 0, samplesPerMinute),
		writeDeltas: make([]float64, 0, samplesPerMinute),
	}

	s.percent = metrics.NewVariableMetric("disk/percent", metrics.ValueTypePercent, &metrics.Range{0, 100})
	s.used = metrics.NewVariableMetric("disk/used", metrics.ValueTypeBytes, nil)
	s.readRate = metrics.NewVariableMetric("disk/io/read_rate", metrics.ValueTypeBytes, nil)
	s.writeRate = metrics.NewVariableMetric("disk/io/write_rate", metrics.ValueTypeBytes, nil)
	s.read1m = metrics.NewVariableMetric("disk/io/read_1m", metrics.ValueTypeBytes, nil)
	s.write1m = metrics.NewVariableMetric("disk/io/write_1m", metrics.ValueTypeBytes, nil)

	reg := metrics.Global()
	reg.RegisterVariable(s.percent)
	reg.RegisterVariable(s.used)
	reg.RegisterVariable(s.readRate)
	reg.RegisterVariable(s.writeRate)
	reg.RegisterVariable(s.read1m)
	reg.RegisterVariable(s.write1m)

	return s
}

func (s *DiskSource) Update(ctx context.Context) error {
	// Get filesystem stats
	var stat syscall.Statfs_t
	if err := syscall.Statfs(s.mountPath, &stat); err != nil {
		return err
	}

	total := stat.Blocks * uint64(stat.Bsize)
	free := stat.Bfree * uint64(stat.Bsize)
	used := total - free

	if s.totalMetric == nil {
		s.totalMetric = metrics.NewConstantMetric("disk/total", float64(total), metrics.ValueTypeBytes, nil)
		metrics.Global().RegisterConstant(s.totalMetric)
	}

	s.percent.UpdateValue(float64(used) / float64(total) * 100)
	s.used.UpdateValue(float64(used))

	// Update I/O stats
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
		if len(fields) < 14 {
			continue
		}

		name := fields[2]
		if !physicalDiskRegex.MatchString(name) {
			continue
		}

		sectorsRead, _ := strconv.ParseUint(fields[5], 10, 64)
		sectorsWritten, _ := strconv.ParseUint(fields[9], 10, 64)
		totalRead += sectorsRead * sectorSize
		totalWrite += sectorsWritten * sectorSize
	}

	if s.prevRead > 0 {
		readDelta := float64(totalRead - s.prevRead)
		writeDelta := float64(totalWrite - s.prevWrite)

		s.readRate.UpdateValue(readDelta)
		s.writeRate.UpdateValue(writeDelta)

		s.readDeltas = append(s.readDeltas, readDelta)
		s.writeDeltas = append(s.writeDeltas, writeDelta)
		if len(s.readDeltas) > samplesPerMinute {
			s.readDeltas = s.readDeltas[1:]
		}
		if len(s.writeDeltas) > samplesPerMinute {
			s.writeDeltas = s.writeDeltas[1:]
		}

		var read1mSum, write1mSum float64
		for _, v := range s.readDeltas {
			read1mSum += v
		}
		for _, v := range s.writeDeltas {
			write1mSum += v
		}
		s.read1m.UpdateValue(read1mSum)
		s.write1m.UpdateValue(write1mSum)
	}

	s.prevRead = totalRead
	s.prevWrite = totalWrite
	return scanner.Err()
}

func (s *DiskSource) Close() error { return nil }
