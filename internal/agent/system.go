package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/devsnurul/simple_panel/internal/agentproto"
)

// ReadSystemInfo describes the machine. root is the file system root.
func ReadSystemInfo(root fs.FS) agentproto.SystemInfo {
	info := agentproto.SystemInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU()}
	info.Hostname, _ = os.Hostname()
	if data, err := fs.ReadFile(root, "etc/os-release"); err == nil {
		for line := range strings.Lines(string(data)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
				info.OS = strings.Trim(v, `"'`)
			}
		}
	}
	if data, err := fs.ReadFile(root, "proc/sys/kernel/osrelease"); err == nil {
		info.Kernel = strings.TrimSpace(string(data))
	}
	return info
}

// Collector turns the kernel's running totals into rates.
type Collector struct {
	root fs.FS
	disk func() (total, used int64, err error)
	last counters
}

type counters struct {
	at              time.Time
	cpuBusy, cpuAll uint64
	rx, tx          uint64
}

func NewCollector(root fs.FS, disk func() (total, used int64, err error)) (*Collector, error) {
	c := &Collector{root: root, disk: disk}
	var err error
	c.last, err = c.counters()
	return c, err
}

// Collect must not be called concurrently.
func (c *Collector) Collect(ctx context.Context) (m agentproto.Metrics, err error) {
	// Rates over less than a second are mostly noise.
	if wait := time.Second - time.Since(c.last.at); wait > 0 {
		select {
		case <-ctx.Done():
			return m, ctx.Err()
		case <-time.After(wait):
		}
	}
	now, err := c.counters()
	if err != nil {
		return m, err
	}
	seconds := now.at.Sub(c.last.at).Seconds()
	if all := delta(now.cpuAll, c.last.cpuAll); all > 0 {
		m.CPUPercent = min(100, 100*delta(now.cpuBusy, c.last.cpuBusy)/all)
	}
	m.NetworkRx = int64(delta(now.rx, c.last.rx) / seconds)
	m.NetworkTx = int64(delta(now.tx, c.last.tx) / seconds)
	c.last = now

	memory := map[string]int64{}
	err = c.lines("proc/meminfo", func(f []string) {
		if len(f) >= 2 {
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			memory[strings.TrimSuffix(f[0], ":")] = kb * 1024
		}
	})
	if err != nil {
		return m, err
	}
	m.MemoryTotal = memory["MemTotal"]
	m.MemoryUsed = max(0, m.MemoryTotal-memory["MemAvailable"])
	if err := c.lines("proc/loadavg", func(f []string) { m.Load1, _ = strconv.ParseFloat(f[0], 64) }); err != nil {
		return m, err
	}
	if err := c.lines("proc/uptime", func(f []string) {
		up, _ := strconv.ParseFloat(f[0], 64)
		m.UptimeSeconds = int64(up)
	}); err != nil {
		return m, err
	}
	if m.DiskTotal, m.DiskUsed, err = c.disk(); err != nil {
		return m, err
	}
	return m, m.Validate()
}

// delta is zero when a counter was reset, for example by removing an interface.
func delta(now, before uint64) float64 {
	if now < before {
		return 0
	}
	return float64(now - before)
}

func (c *Collector) counters() (n counters, err error) {
	n.at = time.Now()
	err = c.lines("proc/stat", func(f []string) {
		if f[0] != "cpu" {
			return
		}
		// user nice system idle iowait irq softirq steal; guest time is already in user
		for i, v := range f[1:min(len(f), 9)] {
			ticks, _ := strconv.ParseUint(v, 10, 64)
			n.cpuAll += ticks
			if i != 3 && i != 4 {
				n.cpuBusy += ticks
			}
		}
	})
	if err != nil {
		return n, err
	}
	return n, c.lines("proc/net/dev", func(f []string) {
		name, first, ok := strings.Cut(strings.Join(f, " "), ":")
		if !ok || virtual(name) {
			return
		}
		if v := strings.Fields(first); len(v) >= 9 {
			rx, _ := strconv.ParseUint(v[0], 10, 64)
			tx, _ := strconv.ParseUint(v[8], 10, 64)
			n.rx, n.tx = n.rx+rx, n.tx+tx
		}
	})
}

// virtual interfaces carry traffic that is also counted on a physical one.
func virtual(name string) bool {
	for _, prefix := range []string{"lo", "docker", "veth", "br-", "virbr", "cni", "flannel", "tun", "wg"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// lines calls do with the fields of every non-empty line.
func (c *Collector) lines(name string, do func(fields []string)) error {
	data, err := fs.ReadFile(c.root, path.Clean(name))
	if err != nil {
		return err
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		if f := strings.Fields(scanner.Text()); len(f) > 0 {
			do(f)
		}
	}
	return scanner.Err()
}

// ListServices asks systemd for its loaded services.
func ListServices(ctx context.Context) (agentproto.ServiceList, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "list-units", "--type=service", "--all", "--no-pager", "--output=json").Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("this server does not use systemd")
	} else if err != nil {
		return nil, fmt.Errorf("systemctl: %w", err)
	}
	return parseServices(out)
}

func parseServices(data []byte) (agentproto.ServiceList, error) {
	var units []struct{ Unit, Load, Active, Sub, Description string }
	if err := json.Unmarshal(data, &units); err != nil {
		return nil, errors.New("systemctl gave an unexpected answer; systemd 246 or newer is required")
	}
	list := agentproto.ServiceList{}
	for _, u := range units {
		if u.Load == "loaded" {
			list = append(list, agentproto.Service{Name: strings.TrimSuffix(u.Unit, ".service"),
				Description: strings.ToValidUTF8(u.Description[:min(len(u.Description), 200)], ""), Active: u.Active, Sub: u.Sub})
		}
	}
	return list, nil
}
