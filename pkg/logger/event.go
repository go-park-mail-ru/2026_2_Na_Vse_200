package logger

import (
	"context"

	"github.com/rs/zerolog"
)

// RecordEvent retains the request-scoped fields of the calling service.
func RecordEvent(ctx context.Context, message string, err error, fields map[string]any) {
	log := zerolog.Ctx(ctx)
	if err != nil {
		log.Error().Err(err).Fields(fields).CallerSkipFrame(2).Msg(message)
		return
	}
	log.Info().Fields(fields).CallerSkipFrame(2).Msg(message)
}
