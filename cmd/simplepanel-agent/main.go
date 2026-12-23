// Command simplepanel-agent connects a server to a Simple Panel control plane.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/devsnurul/simple_panel/internal/agent"
	"github.com/devsnurul/simple_panel/internal/version"
)

const usage = `Usage:
  simplepanel-agent enroll -url URL -token TOKEN   connect this server to a control plane
  simplepanel-agent run                            stay connected
  simplepanel-agent version

Environment:
  SIMPLEPANEL_AGENT_DIR                   where the agent keeps its key (default /var/lib/simplepanel-agent)
  SIMPLEPANEL_AGENT_DISABLED_OPERATIONS   comma-separated operations to refuse
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "simplepanel-agent:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	dir := os.Getenv("SIMPLEPANEL_AGENT_DIR")
	if dir == "" {
		dir = "/var/lib/simplepanel-agent"
	}
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "version":
		fmt.Println(version.Version)
		return nil
	case "enroll":
		flags := flag.NewFlagSet("enroll", flag.ContinueOnError)
		url := flags.String("url", "", "control plane address")
		token := flags.String("token", "", "enrollment token")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if err := agent.Enroll(ctx, dir, *url, *token); err != nil {
			return err
		}
		fmt.Println("Enrolled. Start or restart the agent service to connect.")
		return nil
	case "run":
	default:
		fmt.Fprint(os.Stderr, usage)
		return errors.New("a valid command is required")
	}

	var disabled []string
	for _, name := range strings.Split(os.Getenv("SIMPLEPANEL_AGENT_DISABLED_OPERATIONS"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			disabled = append(disabled, name)
		}
	}
	root := os.DirFS("/")
	collector, err := agent.NewCollector(root, agent.RootDisk)
	if err != nil {
		return err
	}
	a := &agent.Agent{Dir: dir, Version: version.Version, Log: slog.New(slog.NewJSONHandler(os.Stdout, nil)),
		System: agent.ReadSystemInfo(root), Collect: collector.Collect, Services: agent.ListServices, Disabled: disabled}
	return a.Run(ctx)
}
