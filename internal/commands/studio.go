package commands

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"github.com/drblury/hatch/internal/scaffold"
	"github.com/drblury/hatch/internal/studio"
	"github.com/drblury/hatch/internal/ui"
	"github.com/spf13/cobra"
)

func studioCmd() *cobra.Command {
	var port int
	var noOpen bool
	cmd := &cobra.Command{
		Use: "studio", Short: "Design a service or configure this checkout in a local browser",
		Long:    "Build a service, inspect the recipe and review each change before saving.\nInside a Hatch project, Studio edits only your local .env. Keep the link private.\nPress Ctrl+C to stop the server.",
		Example: "  hatch studio\n  hatch studio --port 8430 --no-open",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if port < 0 || port > 65535 {
				return errors.New("choose a port from 1 to 65535, or 0 to pick a free port")
			}
			root, err := os.Getwd()
			if err != nil {
				return err
			}
			current, _ := findProjectRoot()
			space := studio.Workspace{Root: root, NoMotion: terminalOptions(cmd, false).NoMotion, ProjectDir: current, Local: setupProject,
				Install: func(ctx context.Context, dir, name string, files scaffold.Files, skip bool) error {
					return installProjectAt(ctx, dir, name, files, skip, true)
				}}
			listen, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
			if err != nil {
				return fmt.Errorf("start Studio on loopback: %w", err)
			}
			defer func() { _ = listen.Close() }()
			site := studio.New(listen.Addr().String(), space)
			serv := &http.Server{Handler: site, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 5 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10,
				BaseContext: func(net.Listener) context.Context { return cmd.Context() }}
			done := make(chan error, 1)
			go func() { done <- serv.Serve(listen) }()
			cmd.Println(ui.Heading("Hatch Studio"))
			cmd.Println("  " + site.URL())
			cmd.Println("  Private local session  ·  Press Ctrl+C to close")
			if !noOpen && ui.AutoLaunch() {
				if err := openLocalPage(site.URL()); err != nil {
					cmd.Println("  Open the private link above in your browser.")
				}
			}
			select {
			case err = <-done:
				if errors.Is(err, http.ErrServerClosed) {
					return nil
				}
				return err
			case <-cmd.Context().Done():
				shutdown, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				if err = serv.Shutdown(shutdown); err != nil {
					return serv.Close()
				}
				return nil
			}
		},
	}
	cmd.Flags().IntVar(&port, "port", 0, "Local browser port (0 selects a free port)")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Print the private link without opening a browser")
	return cmd
}

// Only pass a local Studio invitation or a loopback explorer URL built by
// this command. Never use an address supplied by an HTTP response.
func openLocalPage(url string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("/usr/bin/open", url)
	case "windows":
		c = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}
