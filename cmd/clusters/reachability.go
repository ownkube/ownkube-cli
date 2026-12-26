package clusters

import (
	"time"

	"github.com/ownkube/okctl/internal/api"
)

// lostState is a short label for a cluster Ownkube can no longer reach in
// your cloud account, or "" when it can (or has not checked yet).
func lostState(c api.Cluster) string {
	if c.Reachability == nil {
		return ""
	}
	switch c.Reachability.State {
	case api.AccessLost:
		return "access lost"
	case api.Gone:
		return "gone"
	}
	return ""
}

// statusText is the cluster's status with its lost state added, so a list
// shows at a glance which clusters need attention.
func statusText(c api.Cluster) string {
	if s := lostState(c); s != "" {
		return c.Status + " (" + s + ")"
	}
	return c.Status
}

// reachabilityRows explains a lost cluster for 'clusters get': what is
// wrong, since when, when Ownkube removes it, and what to do.
func reachabilityRows(c api.Cluster) [][]string {
	r := c.Reachability
	if r == nil {
		return nil
	}
	var what, fix string
	switch r.State {
	case api.AccessLost:
		what = "lost: your cloud account refuses Ownkube's access"
		if c.CloudAccountId != nil && *c.CloudAccountId != "" {
			fix = "give Ownkube its access again with 'okctl aws reconnect " + *c.CloudAccountId + "'"
		} else {
			fix = "give Ownkube its access again in your cloud account"
		}
	case api.Gone:
		what = "gone: the cluster's server or network is no longer in your cloud account"
		fix = "if you deleted it on purpose, there is nothing to do: Ownkube removes it from the dashboard"
	default:
		return [][]string{{"Access", "ok"}}
	}
	rows := [][]string{{"Access", what}}
	if r.Since != "" {
		rows = append(rows, []string{"Problem Since", localTime(r.Since)})
	}
	if r.RemoveAt != "" {
		rows = append(rows, []string{"Removed After", localTime(r.RemoveAt) + " (if the problem stays)"})
	}
	return append(rows, []string{"Next Step", fix})
}

// localTime shows an API timestamp in local time; an unreadable one is shown
// as sent.
func localTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04 MST")
}
