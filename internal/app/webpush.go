package app

import (
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/webpush"
)

// webPushTimeout bounds one request to a push service.
const webPushTimeout = 10 * time.Second

// webPushExecutor sends the owner's notifications to the subscribed
// browsers; without a VAPID key its Pusher is nil and every web-push
// action fails, saying so.
func webPushExecutor(cfg config.Worker, s *store.Store) *webpush.Executor {
	ex := &webpush.Executor{Store: s}
	if cfg.WebPush.On() {
		ex.Pusher = &webpush.Sender{Key: cfg.WebPush.Key, Subject: cfg.WebPush.Subject,
			HTTP: &http.Client{Timeout: webPushTimeout}}
	}
	return ex
}
