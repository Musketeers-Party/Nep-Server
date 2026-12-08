package core

import "log/slog"

type BaseService struct {
	Logger *slog.Logger
}

func NewBaseService(logger *slog.Logger) BaseService {
	return BaseService{
		Logger: logger,
	}
}
