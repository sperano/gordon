package config

import "github.com/sperano/gordon/internal/profile"

// RemovedWorkerVars are the worker settings earlier releases read and
// this one ignores: shadow mode (GORDON_SHADOW, GORDON_SHADOW_WINDOW) and
// the ownership table (GORDON_OWNERSHIP_FILE, whose file is not opened);
// Gordon executes every family unconditionally. GORDON_GITHUB_TOKEN_FILE
// was the read-only GitHub token: the worker reads GitHub as the App
// (GORDON_GITHUB_APP_DIR) and opens no token file. GORDON_SILLAGE_API_URL
// and GORDON_COST_* paced the completion cost notices, which Lucarne's
// run page replaced. A deployment may still set them, so they are never
// refused; the worker logs the ones set.
var RemovedWorkerVars = []string{"GORDON_SHADOW", "GORDON_SHADOW_WINDOW", "GORDON_OWNERSHIP_FILE", "GORDON_GITHUB_TOKEN_FILE",
	"GORDON_SILLAGE_API_URL", "GORDON_COST_WAIT", "GORDON_COST_DEADLINE", "GORDON_COST_REFRESH", "GORDON_COST_LIVE_FOR"}

// removed lists the names of vars that are set, in vars' order.
func (r *reader) removed(vars []string) []string {
	var out []string
	for _, name := range vars {
		if r.str(name, "") != "" {
			out = append(out, name)
		}
	}
	return out
}

// RemovedImageBuildsField is the routing file's push image-build
// catalogue: push builds are fonderie's, so Gordon submits none. A routing
// file rendered before Hollingsworth dropped it still loads.
const RemovedImageBuildsField = "image_builds"

// removedRouting lists the removed routing fields cfg sets and clears
// them, so nothing keeps their content.
func removedRouting(cfg *profile.Config) []string {
	if len(cfg.RemovedImageBuilds) == 0 {
		return nil
	}
	cfg.RemovedImageBuilds = nil
	return []string{RemovedImageBuildsField}
}
