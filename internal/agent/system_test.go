package agent

import (
	"context"
	"io/fs"
	"os"
	"runtime"
	"testing"
	"testing/fstest"
	"time"
)

func proc(stat, network string) fstest.MapFS {
	f := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	return fstest.MapFS{
		"proc/stat":                 f("cpu  " + stat + "\ncpu0 1 1 1 1\nintr 5\n"),
		"proc/net/dev":              f("Inter-|   Receive  |  Transmit\n face |bytes packets\n" + network),
		"proc/meminfo":              f("MemTotal:       1000 kB\nMemFree:         100 kB\nMemAvailable:    400 kB\n"),
		"proc/loadavg":              f("0.52 0.58 0.59 1/389 12345\n"),
		"proc/uptime":               f("3600.25 7000.00\n"),
		"proc/sys/kernel/osrelease": f("6.8.0-45-generic\n"),
		"etc/os-release":            f("NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\n"),
	}
}

func TestCollect(t *testing.T) {
	disk := func() (int64, int64, error) { return 200, 50, nil }
	c, err := NewCollector(proc("100 0 100 700 100 0 0 0 0 0", "  eth0: 1000 1 0 0 0 0 0 0 5000 1 0 0 0 0 0 0\n"), disk)
	if err != nil {
		t.Fatal(err)
	}
	c.last.at = time.Now().Add(-10 * time.Second)
	// 100 more ticks: 25 busy, 60 idle, 15 waiting for disk. docker0 must not count.
	c.root = proc("120 0 105 760 115 0 0 0 0 0", "  eth0:21000 1 0 0 0 0 0 0 4000 1 0 0 0 0 0 0\ndocker0: 999999 1 0 0 0 0 0 0 999999 1 0 0 0 0 0 0\n")
	m, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m.CPUPercent != 25 || m.MemoryTotal != 1000*1024 || m.MemoryUsed != 600*1024 || m.Load1 != 0.52 || m.UptimeSeconds != 3600 || m.DiskPercent() != 25 {
		t.Errorf("got %+v", m)
	}
	if m.NetworkRx < 1990 || m.NetworkRx > 2000 || m.NetworkTx != 0 { // tx counter went backwards
		t.Errorf("network rx %d, tx %d", m.NetworkRx, m.NetworkTx)
	}
	if info := ReadSystemInfo(c.root); info.OS != "Ubuntu 24.04.1 LTS" || info.Kernel != "6.8.0-45-generic" {
		t.Errorf("got %+v", info)
	}
}

func TestCollectOnThisMachine(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs Linux")
	}
	var root fs.FS = os.DirFS("/")
	c, err := NewCollector(root, RootDisk)
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m.UptimeSeconds == 0 || m.MemoryUsed == 0 || m.DiskUsed == 0 || ReadSystemInfo(root).Kernel == "" {
		t.Errorf("implausible: %+v", m)
	}
}

func TestParseServices(t *testing.T) {
	list, err := parseServices([]byte(`[{"unit":"ssh.service","load":"loaded","active":"active","sub":"running","description":"OpenBSD Secure Shell server"},
		{"unit":"gone.service","load":"not-found","active":"inactive","sub":"dead","description":"gone.service"}]`))
	if err != nil || len(list) != 1 || list[0].Name != "ssh" {
		t.Errorf("got %+v, %v", list, err)
	}
	if _, err := parseServices([]byte("UNIT LOAD ACTIVE")); err == nil {
		t.Error("table output accepted")
	}
}
