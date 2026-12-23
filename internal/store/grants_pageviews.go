package store

// pageViewTables are the web app's daily page views: the web role
// counts them, the worker reads and prunes them; the receiver never
// touches them.
var pageViewTables = []string{
	"page_views",
}

// pageViewColumns are the page_views columns: the web role inserts a
// day's first view and reads the count it adds to (ON CONFLICT), and
// updates only the count.
const (
	pageViewColumns   = "route, day, views"
	webPageViewUpdate = "views"
)

// webPageViewGrants are the web role's rights on pageViewTables
// (store.RecordPageView): no DELETE.
func webPageViewGrants(role string) []string {
	return []string{
		"GRANT SELECT (" + pageViewColumns + "), INSERT (" + pageViewColumns + "), UPDATE (" + webPageViewUpdate +
			") ON page_views TO " + role,
	}
}

// workerPageViewGrants are the worker's rights on pageViewTables: it
// reads the counts (usage_report) and deletes the days past their
// retention (store.PrunePageViews), never writes a count.
func workerPageViewGrants(role string) []string {
	return []string{
		"GRANT SELECT (" + pageViewColumns + "), DELETE ON page_views TO " + role,
	}
}
