package events

import "context"

// EventSink reports application events without coupling use cases to a logging backend.
type EventSink func(ctx context.Context, message string, err error, fields map[string]any)

func (sink EventSink) Record(ctx context.Context, message string, err error, fields map[string]any) {
	if sink != nil {
		sink(ctx, message, err, fields)
	}
}
