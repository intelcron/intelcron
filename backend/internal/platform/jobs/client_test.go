package jobs

import (
	"strings"
	"testing"
	"time"
)

func TestNewClientRejectsAShortSchedulerInterval(t *testing.T) {
	_, err := NewClient(nil, Options{
		Scheduler:         true,
		Queues:            map[string]int{QueueScheduler: 1},
		SchedulerInterval: 30 * time.Second,
	})
	if err == nil || !strings.Contains(err.Error(), "must be at least 1m0s") {
		t.Errorf("30s interval: %v", err)
	}
}
