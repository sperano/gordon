package submit

import (
	"context"

	"github.com/sperano/gordon/internal/kelos"
)

// listEach lists the Tasks each selector selects, in selector order, a
// Task two selectors select once: a reader selects once per label prefix
// (tasklabel.Prefixes) while Tasks carry either.
func listEach(ctx context.Context, api TaskAPI, selectors []string) ([]kelos.Task, error) {
	seen := map[string]bool{}
	var out []kelos.Task
	for _, sel := range selectors {
		tasks, err := api.List(ctx, sel)
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			if !seen[t.Metadata.Name] {
				seen[t.Metadata.Name] = true
				out = append(out, t)
			}
		}
	}
	return out, nil
}
