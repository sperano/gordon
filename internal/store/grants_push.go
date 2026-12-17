package store

// notificationTables are the owner's notifications and the browsers
// subscribed to them: the web role lists and marks the notifications and
// stores the subscriptions; the worker pushes the notifications to the
// subscriptions (webpush.Executor).
var notificationTables = []string{
	"notifications",
	"push_subscriptions",
}

// Notification rights of the web role: it reads every notification
// column and updates only the read mark (store.MarkNotificationsRead),
// inserting nothing (the tasks' status trigger writes the rows); it
// stores a subscription's endpoint and keys, renews its keys and deletes
// it (store.SavePushSubscription, store.DeletePushSubscription).
const (
	webNotificationUpdate     = "read_at"
	webPushSubscriptionInsert = "endpoint, p256dh, auth"
	webPushSubscriptionUpdate = "p256dh, auth, updated_at"
)

// workerNotificationColumns are the notification columns the worker
// reads to push one (store.PushNote); it writes none.
const workerNotificationColumns = "id, task_id, kind, read_at"

// webPushGrants are the web role's rights on notificationTables.
func webPushGrants(role string) []string {
	return []string{
		"GRANT SELECT, UPDATE (" + webNotificationUpdate + ") ON notifications TO " + role,
		"GRANT SELECT, INSERT (" + webPushSubscriptionInsert + "), UPDATE (" + webPushSubscriptionUpdate +
			"), DELETE ON push_subscriptions TO " + role,
	}
}

// workerPushGrants are the worker's rights on notificationTables: it
// reads the subscriptions and deletes one its push service answers
// gone, never stores or changes one.
func workerPushGrants(role string) []string {
	return []string{
		"GRANT SELECT (" + workerNotificationColumns + ") ON notifications TO " + role,
		"GRANT SELECT, DELETE ON push_subscriptions TO " + role,
	}
}
