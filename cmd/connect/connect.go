// Package connect implements `okctl connect`: open psql, mysql, mongosh or
// valkey-cli against an Ownkube database or cache, or hold a local tunnel to
// it for GUI tools. Uses the public endpoint when it is on, otherwise an SSH
// tunnel through the region's SSH endpoint.
package connect

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"

	"github.com/ownkube/okctl/cmd/internal/ux"
	"github.com/ownkube/okctl/internal/sshconn"
	"github.com/spf13/cobra"
)

// New returns the `okctl connect` command.
func New() *cobra.Command {
	var (
		serviceFlag  string
		tunnelOnly   bool
		portFlag     int
		viaSSH       bool
		identityFlag string
		yesFlag      bool
	)

	cmd := &cobra.Command{
		Use:   "connect [app]",
		Short: "Open a client for a database or cache, or a local tunnel to it",
		Long: "Open a client connected to an Ownkube database or cache. okctl picks the\n" +
			"client for the engine: psql for Postgres, valkey-cli for a cache.\n\n" +
			"When public access is on, okctl connects to the public endpoint. Otherwise\n" +
			"(or with --ssh) it opens a private tunnel over SSH to a local port; the first\n" +
			"time, okctl sets up an SSH key for you as 'okctl ssh' does. Private tunnels\n" +
			"need Ownkube Compute.\n\n" +
			"--tunnel-only keeps the tunnel open and prints a local connection string\n" +
			"for GUI tools (TablePlus, DBeaver, RedisInsight) until you\n" +
			"press Ctrl+C.",
		Example: "  okctl connect dep_db\n" +
			"  okctl connect dep_db --tunnel-only --port 15432",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			flag := serviceFlag
			if len(args) == 1 {
				flag = args[0]
			}
			cl, err := ux.RequireClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			depID, err := ux.ResolveApp(ctx, cl, flag, ux.Scope{}, ".")
			if err != nil {
				return err
			}

			info, err := cl.ConnectionInfo(ctx, depID)
			if err != nil {
				return err
			}
			if info.Paused {
				return fmt.Errorf("this %s is paused for billing and accepts no connections until it resumes", info.ResourceType)
			}

			eng := engineOf(info)

			if !viaSSH && !tunnelOnly && portFlag == 0 && info.PublicReady && info.PublicUri != "" {
				return launchClient(ctx, eng, info.PublicUri)
			}

			target, err := sshconn.GetTarget(ctx, cl, depID)
			if err != nil {
				if eng == engineMySQL || eng == engineMongoDB {
					return tunnelRefused(err, eng, info)
				}
				return ux.Refusal(err)
			}
			if target.Kind == "app" {
				return fmt.Errorf("%s is an app; 'okctl connect' is for databases and caches. Use 'okctl ssh %s' for a shell",
					target.Name, depID)
			}

			c, redial, err := sshconn.OpenRedialable(ctx, cl, target, sshconn.OpenOptions{
				EnsureOptions: sshconn.EnsureOptions{IdentityFile: identityFlag, Yes: yesFlag, Log: cmd.ErrOrStderr()},
			})
			if err != nil {
				return err
			}
			defer c.Close()

			// The SSH target names the port to forward to; an older API
			// leaves it out, and the connection info's port stands in.
			port := target.Port
			if port == 0 {
				port = int(info.Port)
			}
			ln, err := listen(portFlag, port, tunnelOnly)
			if err != nil {
				return err
			}
			localPort := ln.Addr().(*net.TCPAddr).Port
			uri := localURI(info, eng, localPort)

			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			remote := net.JoinHostPort("localhost", strconv.Itoa(port))
			// If the SSH session drops, Forward redials and keeps the local
			// port, so only open client connections need to reconnect.
			stderr := cmd.ErrOrStderr()
			fwdErr := make(chan error, 1)
			go func() {
				fwdErr <- sshconn.Forward(ctx, c, redial, ln, remote, sshconn.ForwardHooks{
					ConnFailed: func(err error) {
						fmt.Fprintf(stderr, "Tunnel connection failed: %v\n", err)
					},
					Reconnecting: func() {
						fmt.Fprintln(stderr, "Tunnel dropped, reconnecting...")
					},
					Reconnected: func() {
						fmt.Fprintln(stderr, "Tunnel reconnected.")
					},
				})
			}()

			if tunnelOnly {
				if ux.IsStructured() {
					if err := ux.Print(cmd.OutOrStdout(), map[string]any{
						"host": "127.0.0.1", "port": localPort, "uri": uri,
					}); err != nil {
						return err
					}
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "Tunnel open on 127.0.0.1:%d\n", localPort)
					fmt.Fprintf(cmd.OutOrStdout(), "Connection string: %s\n", uri)
					fmt.Fprintln(cmd.ErrOrStderr(), "Press Ctrl+C to close.")
				}
				sig, stop := signal.NotifyContext(ctx, os.Interrupt)
				defer stop()
				select {
				case <-sig.Done():
					return nil
				case err := <-fwdErr:
					if err != nil {
						return fmt.Errorf("tunnel closed: %w", err)
					}
					return fmt.Errorf("tunnel closed")
				}
			}

			return launchClient(ctx, eng, uri)
		},
	}

	cmd.Flags().StringVarP(&serviceFlag, "service", "s", "", "App name or id (defaults to this directory's link)")
	cmd.Flags().BoolVar(&tunnelOnly, "tunnel-only", false, "Hold a local tunnel open instead of launching a client")
	cmd.Flags().IntVar(&portFlag, "port", 0, "Local port for the tunnel (default: the standard port if free, else any free port)")
	cmd.Flags().BoolVar(&viaSSH, "ssh", false, "Use a private SSH tunnel even when public access is on")
	cmd.Flags().StringVarP(&identityFlag, "identity-file", "i", "", "SSH private key to use (added to your account if needed)")
	cmd.Flags().BoolVarP(&yesFlag, "yes", "y", false, "Create and add an SSH key without asking when none is set up")
	return cmd
}

// listen binds the tunnel's local port on loopback: the requested one, else
// the datastore's standard port when free (tunnel-only, so GUI tools can use
// their defaults), else any free port.
func listen(requested, standard int, preferStandard bool) (net.Listener, error) {
	if requested != 0 {
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(requested)))
		if err != nil {
			return nil, fmt.Errorf("local port %d is not available: %w", requested, err)
		}
		return ln, nil
	}
	if preferStandard && standard != 0 {
		if ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(standard))); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", "127.0.0.1:0")
}
