package connect

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"

	"github.com/ownkube/okctl/cmd/internal/ux"
	"github.com/ownkube/okctl/internal/api"
	"github.com/ownkube/okctl/internal/sshconn"
)

// engine is the kind of datastore okctl connects to; it picks the client and
// the shape of the local connection string.
type engine string

const (
	enginePostgres engine = "postgres"
	engineMySQL    engine = "mysql"
	engineMongoDB  engine = "mongodb"
	engineCache    engine = "cache"
)

// label is the engine's name as users know it.
func (e engine) label() string {
	switch e {
	case engineMySQL:
		return "MySQL"
	case engineMongoDB:
		return "MongoDB"
	case engineCache:
		return "cache"
	default:
		return "Postgres"
	}
}

// engineOf maps the API's engine to the client okctl starts. Valkey and Redis
// share one client; anything else on a database is Postgres.
func engineOf(info *api.ConnectionInfo) engine {
	if info.ResourceType != api.ConnectionInfoResourceTypeDatabase {
		return engineCache
	}
	switch info.Engine {
	case api.ConnectionInfoEngineMysql:
		return engineMySQL
	case api.ConnectionInfoEngineMongodb:
		return engineMongoDB
	default:
		return enginePostgres
	}
}

// localURI builds a connection string for the tunnel's local end. The tunnel
// itself is encrypted, so the local hop is plaintext, except for MySQL, which
// needs TLS to sign in (it is required there, not verified).
func localURI(info *api.ConnectionInfo, eng engine, port int) string {
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	user := url.UserPassword(info.Username, info.Password)
	switch eng {
	case enginePostgres:
		u := url.URL{Scheme: "postgresql", User: user, Host: host, Path: "/" + info.Database, RawQuery: "sslmode=disable"}
		return u.String()
	case engineMySQL:
		u := url.URL{Scheme: "mysql", User: user, Host: host, Path: "/" + info.Database, RawQuery: "ssl-mode=REQUIRED"}
		return u.String()
	case engineMongoDB:
		u := url.URL{Scheme: "mongodb", User: user, Host: host, Path: "/" + info.Database, RawQuery: "authSource=admin&directConnection=true"}
		return u.String()
	default:
		u := url.URL{Scheme: "redis", Host: host}
		if info.Password != "" {
			u.User = url.UserPassword("default", info.Password)
		}
		return u.String()
	}
}

// clientCommand finds the client for eng and the arguments (and extra
// environment) that connect it to uri.
func clientCommand(eng engine, uri string) (bin string, argv, env []string, err error) {
	switch eng {
	case enginePostgres:
		if p, e := exec.LookPath("psql"); e == nil {
			return p, []string{uri}, nil, nil
		}
		return "", nil, nil, notInstalled("psql")
	case engineMySQL:
		if p, e := exec.LookPath("mysql"); e == nil {
			argv, env, err := mysqlArgs(uri)
			return p, argv, env, err
		}
		if p, e := exec.LookPath("mysqlsh"); e == nil {
			return p, []string{"--sql", uri}, nil, nil
		}
		return "", nil, nil, notInstalled("mysql or mysqlsh")
	case engineMongoDB:
		if p, e := exec.LookPath("mongosh"); e == nil {
			return p, []string{uri}, nil, nil
		}
		return "", nil, nil, notInstalled("mongosh")
	default:
		for _, name := range []string{"valkey-cli", "redis-cli"} {
			if p, e := exec.LookPath(name); e == nil {
				argv := []string{"-u", uri}
				// The public cache endpoint needs SNI, and valkey-cli/redis-cli
				// send none over TLS unless told to.
				if u, e := url.Parse(uri); e == nil && u.Scheme == "rediss" {
					argv = append(argv, "--sni", u.Hostname())
				}
				return p, argv, nil, nil
			}
		}
		return "", nil, nil, notInstalled("valkey-cli or redis-cli")
	}
}

// tunnelRefused explains a refused private tunnel to a MySQL or MongoDB
// database, where the public endpoint may be the only way in.
func tunnelRefused(err error, eng engine, info *api.ConnectionInfo) error {
	if !errors.Is(err, sshconn.ErrNotAvailable) {
		return ux.Refusal(err)
	}
	if info.PublicHostname != "" && !info.PublicReady {
		return fmt.Errorf("a private tunnel to this %s database is not available, and its public endpoint is not ready yet. "+
			"Try again in a minute", eng.label())
	}
	return fmt.Errorf("a private tunnel to this %s database is not available: it needs Ownkube Compute, "+
		"and you need to be an owner or admin of its organization. "+
		"Turn on public access for it, then run 'okctl connect' again", eng.label())
}

func notInstalled(want string) error {
	return fmt.Errorf("%s is not installed. Install it, or run with --tunnel-only and use any client", want)
}

// mysqlArgs turns a mysql:// connection string into mysql client flags. The
// classic client takes no URI. The password goes in MYSQL_PWD, not argv, so
// other local users can't read it from the process list.
func mysqlArgs(uri string) (argv, env []string, err error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the MySQL connection string: %w", err)
	}
	argv = []string{"--host", u.Hostname()}
	if p := u.Port(); p != "" {
		argv = append(argv, "--port", p)
	}
	if u.User != nil {
		argv = append(argv, "--user", u.User.Username())
		if pw, ok := u.User.Password(); ok {
			env = append(env, "MYSQL_PWD="+pw)
		}
	}
	if mode := u.Query().Get("ssl-mode"); mode != "" {
		argv = append(argv, "--ssl-mode="+mode)
	}
	if db := strings.TrimPrefix(u.Path, "/"); db != "" {
		argv = append(argv, "--database", db)
	}
	return argv, env, nil
}

// launchClient runs eng's client against uri, attached to this terminal, and
// exits with its status.
func launchClient(ctx context.Context, eng engine, uri string) error {
	bin, argv, env, err := clientCommand(eng, uri)
	if err != nil {
		return err
	}

	// The client owns Ctrl+C (cancel a query, clear a line); okctl swallows it
	// while the client runs so the tunnel stays up. Notify, not Ignore: an
	// ignored signal would be inherited by the client.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)

	child := exec.CommandContext(ctx, bin, argv...)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	if len(env) > 0 {
		child.Env = append(os.Environ(), env...)
	}
	err = child.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		os.Exit(exitErr.ExitCode())
	}
	return err
}
