package app

import (
	"log/slog"

	"github.com/DigitalTolk/ex/internal/service"
)

// wireSessionRevoke puts the admin's "Sign everyone out" on the durable task
// queue, with a queue and a worker of its own apart from the push pipeline's.
func (a *App) wireSessionRevoke() {
	c, n := &a.chat, &a.notify
	c.users.SetSessionRevokeQueue(n.queue)
	worker := service.NewAsynqPushWorker(n.taskRedis, nil, service.AsynqPushWorkerConfig{
		Concurrency: service.SessionsWorkerConcurrency,
		Queues:      map[string]int{service.SessionsTaskQueue: 1},
	})
	worker.Handle(service.TaskTypeRevokeSessions, c.users.RevokeSessionsTaskHandler())
	if err := startTaskWorker(worker); err != nil {
		slog.Error("sessions worker failed to start: sign-everyone-out runs wait for another instance", "error", err)
		return
	}
	a.onClose(worker.Shutdown)
}
