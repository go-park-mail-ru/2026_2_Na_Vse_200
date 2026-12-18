package authrpc

import (
	"context"
	"errors"

	"2026_2_Na_Vse_200/auth-microservice/sessions"
	"github.com/rs/zerolog"
)

// Keep transport logging outside session policy and persistence.
func logResult(ctx context.Context, operation string, err error) {
	log := zerolog.Ctx(ctx).With().Str("layer", "usecase").Str("operation", operation).Logger()
	const message = "операция сессии завершена"
	switch {
	case err == nil:
		log.Info().Str("outcome", "ok").Msg(message)
	case errors.Is(err, sessions.ErrSessionNotFound):
		log.Debug().Str("outcome", "denied").Str("reason", "session_not_found").Msg(message)
	case errors.Is(err, sessions.ErrSessionExpired):
		log.Debug().Str("outcome", "denied").Str("reason", "session_expired").Msg(message)
	case errors.Is(err, sessions.ErrSessionRevoked):
		log.Debug().Str("outcome", "denied").Str("reason", "session_revoked").Msg(message)
	case errors.Is(err, sessions.ErrCredentialsChanged):
		log.Debug().Str("outcome", "denied").Str("reason", "credentials_changed").Msg(message)
	case errors.Is(err, sessions.ErrForbidden):
		log.Debug().Str("outcome", "denied").Str("reason", "profile_forbidden").Msg(message)
	case errors.Is(err, context.Canceled):
		log.Debug().Str("outcome", "canceled").Msg(message)
	case errors.Is(err, context.DeadlineExceeded):
		log.Warn().Str("outcome", "deadline_exceeded").Msg(message)
	default:
		log.Error().Str("outcome", "error").Str("reason", "repository_error").Msg(message)
	}
}
