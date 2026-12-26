// Package ux holds shared helpers for cobra subcommand packages: the resolved
// global flag state, an authenticated client factory, output rendering, and a
// few stdin/string utilities. Subpackages depend on ux rather than reaching
// back into the parent cmd package, which avoids import cycles.
package ux

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"

	"github.com/ownkube/okctl/internal/client"
	"github.com/ownkube/okctl/internal/config"
	linkstore "github.com/ownkube/okctl/internal/link"
	"github.com/ownkube/okctl/internal/output"
)

// Globals captures the runtime state cmd/root resolves once per invocation.
type Globals struct {
	APIURL       string
	OutputFormat string
	Organization string
	Config       *config.Manager
}

var g Globals

// Set installs the resolved global state. Called from cmd/root's
// PersistentPreRunE before any subcommand runs.
func Set(globals Globals) { g = globals }

// APIURL returns the resolved API base URL.
func APIURL() string { return g.APIURL }

// SetOutputFormat overrides the output format for the rest of the invocation,
// for commands with their own --json switch.
func SetOutputFormat(format string) { g.OutputFormat = format }

// OutputFormat returns the resolved output format ("table", "json", "yaml").
func OutputFormat() string { return g.OutputFormat }

// Organization returns the resolved default organization ID, or "" when none is
// configured (single-org accounts don't need one).
func Organization() string { return g.Organization }

// IsStructured reports whether the output format expects a structured
// (machine-readable) encoder rather than a human-readable table.
func IsStructured() bool {
	return g.OutputFormat == "json" || g.OutputFormat == "yaml"
}

// Config returns the active config manager.
func Config() *config.Manager { return g.Config }

// RequireAuth loads credentials and returns an error if not logged in.
func RequireAuth() (*config.Credentials, error) {
	creds, err := g.Config.LoadCredentials()
	if err != nil {
		return nil, err
	}
	if creds == nil {
		return nil, fmt.Errorf("not logged in — run 'okctl login' first")
	}
	return creds, nil
}

// RequireClient returns an authenticated API client or an error if the user
// is not logged in.
func RequireClient() (*client.Client, error) {
	creds, err := RequireAuth()
	if err != nil {
		return nil, err
	}
	return client.New(g.APIURL, creds.APIKey, g.Organization)
}

// ResolveDeployment returns the target deployment id: flag when set, otherwise
// the deployment bound to dir via `okctl link`.
func ResolveDeployment(flag, dir string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	key, err := linkstore.ResolveKey(dir)
	if err != nil {
		return "", err
	}
	binding, ok, err := linkstore.NewManager(g.Config.Dir()).Get(key)
	if err != nil {
		return "", err
	}
	if !ok || binding.DeploymentID == "" {
		return "", fmt.Errorf(
			"no deployment for this directory — pass --service or run 'okctl link' first")
	}
	return binding.DeploymentID, nil
}

// Print writes data using the configured output format.
func Print(w io.Writer, data any) error {
	return output.New(w, g.OutputFormat).Print(data)
}

// Deref safely dereferences a string pointer, returning "" if nil.
func Deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// UnionString renders a generated string|date-time|null union field (e.g.
// AlertFiring_StartsAt) as its plain string value, or "" when null.
func UnionString(v json.Marshaler) string {
	raw, err := v.MarshalJSON()
	if err != nil {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// ReadFileOrStdin reads bytes from path, or from stdin when path is "-".
func ReadFileOrStdin(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

// DashboardOrigin is the scheme and host of the configured API URL, which also
// serves the dashboard. It leaves out a "user:pass@" in the API URL: a browser
// blocks a page's own requests when the page's address carries credentials.
func DashboardOrigin() (string, error) {
	u, err := url.Parse(APIURL())
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("can't read a dashboard address from the API URL; check --api-url, OKCTL_API_URL or api_url in config.yaml")
	}
	return u.Scheme + "://" + u.Host, nil
}

// OpenBrowser attempts to open url in the user's default browser. It returns an
// error when the platform is unsupported or the launcher fails to start.
func OpenBrowser(url string) error {
	var binary string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		binary = "open"
	case "linux":
		binary = "xdg-open"
	case "windows":
		binary = "rundll32"
		args = []string{"url.dll,FileProtocolHandler"}
	default:
		return fmt.Errorf("unsupported platform")
	}
	args = append(args, url)
	return exec.Command(binary, args...).Start()
}
