-- Page views: how many times a day the owner opened each page of the
-- web app, by route pattern (/tasks/:id/graph: never a task id, a
-- project name or a query), for usage_report. No click, timing or page
-- content is kept. The web role counts a view (store.RecordPageView,
-- the route checked against pageview.Routes); the worker reads the
-- counts and prunes the days past pageview.RetentionDays
-- (store.PrunePageViews). The route bound is pageview.MaxRouteBytes.
CREATE TABLE page_views (
    route text   NOT NULL CHECK (route <> '' AND octet_length(route) <= 64),
    day   date   NOT NULL,
    views bigint NOT NULL CHECK (views > 0),
    PRIMARY KEY (route, day)
);

-- The retention prune deletes by day.
CREATE INDEX page_views_day ON page_views (day);
