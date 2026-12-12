package triggers

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

// Scheduler periodically evaluates enabled `source = "schedule"` trigger rules
// and feeds due runs through Processor (enforcing budget & dedupe circuit breakers).
type Scheduler struct {
	Store     store.Store
	Processor *Processor
	Interval  time.Duration
	Logger    *slog.Logger
}

func (s *Scheduler) Run(ctx context.Context) {
	poll := s.Interval
	if poll <= 0 {
		poll = 1 * time.Minute
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if _, err := s.TickOnce(ctx, now.UTC()); err != nil && s.Logger != nil {
				s.Logger.Warn("scheduled trigger tick failed", "err", err)
			}
		}
	}
}

// TickOnce evaluates all enabled scheduled rules and triggers those whose interval has elapsed.
func (s *Scheduler) TickOnce(ctx context.Context, now time.Time) (int, error) {
	rules, err := s.Store.ListEnabledTriggerRulesBySource(ctx, domain.TriggerSourceSchedule)
	if err != nil {
		return 0, err
	}

	fired := 0
	for _, rule := range rules {
		intervalMins := rule.Filter.IntervalMinutes
		if intervalMins <= 0 {
			continue
		}
		interval := time.Duration(intervalMins) * time.Minute
		if rule.LastTriggeredAt != nil && now.Sub(*rule.LastTriggeredAt) < interval {
			continue
		}

		title := rule.Filter.PromptTitle
		if title == "" {
			title = fmt.Sprintf("Scheduled autonomous task: %s", rule.Name)
		}
		bucket := now.Truncate(interval).Format(time.RFC3339)

		outcome, err := s.Processor.ProcessRule(ctx, rule, ParsedEvent{
			Action:      ActionCreateTask,
			EventType:   "schedule.tick",
			Title:       title,
			Description: rule.Filter.PromptDescription,
			DedupeKey:   fmt.Sprintf("schedule:%s:%s", rule.ID, bucket),
		}, nil)
		if err != nil {
			if s.Logger != nil {
				s.Logger.Warn("scheduled rule failed", "rule_id", rule.ID, "err", err)
			}
			continue
		}
		if outcome.Event.Status == domain.TriggerEventAccepted {
			fired++
		}
	}
	return fired, nil
}
