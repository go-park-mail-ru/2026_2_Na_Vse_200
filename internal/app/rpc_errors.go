package app

import (
	"2026_2_Na_Vse_200/internal/models"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func mapRPCDependencyError(err error) error {
	switch status.Code(err) {
	case codes.Unavailable:
		return models.ErrDependencyUnavailable
	case codes.DeadlineExceeded:
		return models.ErrDependencyTimeout
	default:
		return err
	}
}
