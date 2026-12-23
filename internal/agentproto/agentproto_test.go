package agentproto

import (
	"context"
	"strings"
	"testing"
)

func TestInvalidReportsAreRefused(t *testing.T) {
	good := Metrics{MemoryTotal: 1, DiskTotal: 1}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Metrics){
		"cpu":     func(m *Metrics) { m.CPUPercent = 101 },
		"memory":  func(m *Metrics) { m.MemoryUsed = 2 },
		"no disk": func(m *Metrics) { m.DiskTotal = 0 },
		"network": func(m *Metrics) { m.NetworkRx = -1 },
	} {
		m := good
		change(&m)
		if m.Validate() == nil {
			t.Errorf("%s: accepted %+v", name, m)
		}
	}
	if (SystemInfo{Hostname: "a\x00"}).Validate() == nil || (SystemInfo{OS: strings.Repeat("a", 257)}).Validate() == nil {
		t.Error("unstorable system information accepted")
	}
}

func TestOperationInputIsStrict(t *testing.T) {
	_, h := Handle(ListServices, func(context.Context, Empty) (ServiceList, error) { return ServiceList{}, nil })
	if _, err := h(context.Background(), []byte(`{}`)); err != nil {
		t.Error(err)
	}
	for _, input := range []string{``, `{"command":"id"}`, `[]`} {
		if _, err := h(context.Background(), []byte(input)); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
