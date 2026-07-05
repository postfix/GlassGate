// Package log is a thin structured-logging adapter over stdlib log/slog. It
// emits the SPEC §16 lifecycle events as JSON records shaped
// {"event":..,"session_id":..,...,"ts":..}. It carries no domain knowledge and
// must never log typed passwords or full form contents.
package log

import (
	"context"
	"log/slog"
	"os"
	"time"
)

// New builds a JSON slog logger writing to stdout at the given level. The
// handler renames slog's built-in "msg" to "event" and its "time" to an
// RFC3339 "ts", so every record matches the SPEC §16 shape.
func New(level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) != 0 {
				return a
			}
			switch a.Key {
			case slog.TimeKey:
				a.Key = "ts"
				a.Value = slog.StringValue(a.Value.Time().UTC().Format(time.RFC3339))
			case slog.MessageKey:
				a.Key = "event"
			}
			return a
		},
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

// Event emits a lifecycle record whose "event" field is the given event name,
// with any additional structured attributes (e.g. slog.String("session_id",
// id)). The "ts" timestamp is added by the handler configured in New.
func Event(logger *slog.Logger, event string, attrs ...slog.Attr) {
	logger.LogAttrs(context.Background(), slog.LevelInfo, event, attrs...)
}
