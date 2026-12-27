package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/chiendao1808/atlassian-mcp/internal/app"
	"github.com/chiendao1808/atlassian-mcp/internal/bitbucket"
	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/confluence"
	"github.com/chiendao1808/atlassian-mcp/internal/jira"
	"github.com/chiendao1808/atlassian-mcp/internal/setup"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// version is overridden by release builds with -ldflags "-X main.version=...".
var version = "0.1.0"

// The installers run --help on a new binary and require the exact "Capabilities: setup" line.
const help = `Usage:
  atlassian-mcp                  start the MCP server with settings from environment variables
  atlassian-mcp --config PATH    start the MCP server with settings from this file only
  atlassian-mcp setup            sign in and add the server to your coding agents
  atlassian-mcp --version        print the version

Capabilities: setup
`

func main() {
	if len(os.Args) > 1 && os.Args[1] == "setup" {
		if len(os.Args) > 2 {
			usageError("setup does not take any options")
		}
		os.Exit(setup.Run(context.Background(), os.Stderr))
	}

	flags := flag.NewFlagSet("atlassian-mcp", flag.ContinueOnError)
	flags.Usage = func() {}
	showVersion := flags.Bool("version", false, "")
	configPath := flags.String("config", "", "")
	if err := flags.Parse(os.Args[1:]); errors.Is(err, flag.ErrHelp) {
		fmt.Print(help)
		return
	} else if err != nil {
		os.Exit(2)
	}
	if flags.NArg() > 0 {
		usageError("unexpected argument, or setup used together with another option")
	}
	if *showVersion {
		fmt.Println("atlassian-mcp " + version)
		return
	}

	// Choose the source once. Every setting and later credential lookup uses only this one.
	lookup := os.Getenv
	flags.Visit(func(f *flag.Flag) {
		if f.Name != "config" {
			return
		}
		file, err := config.LoadFile(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "cannot use the --config file:", err)
			os.Exit(1)
		}
		for _, problem := range file.ModuleErrors() {
			fmt.Fprintln(os.Stderr, "module disabled by the --config file:", problem)
		}
		lookup = file.Lookup
	})
	startServer(lookup)
}

func usageError(message string) {
	fmt.Fprintf(os.Stderr, "atlassian-mcp: %s; see atlassian-mcp --help\n", message)
	os.Exit(2)
}

func startServer(lookup func(string) string) {
	shared, _, err := config.LoadShared(lookup)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	jiraModule := jira.NewModule(lookup)
	confluenceModule := confluence.NewModule(lookup)
	server, statuses := app.NewServer(version, shared, os.Stderr, jiraModule, confluenceModule, bitbucket.NewModule(lookup, os.Stderr))
	if !statuses["jira"].Enabled && !statuses["confluence"].Enabled && !statuses["bitbucket"].Enabled {
		fmt.Fprintln(os.Stderr, "no Atlassian business module enabled")
	}
	ctx := context.Background()
	if statuses["jira"].Enabled {
		go jiraModule.AutoAuthenticate(ctx, os.Stderr)
	}
	if statuses["confluence"].Enabled {
		go confluenceModule.AutoAuthenticate(ctx, os.Stderr)
	}
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
