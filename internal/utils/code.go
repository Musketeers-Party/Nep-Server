package utils

// Code is a stable API response identifier shared by the server's modules.
type Code string

const (
	Success                Code = "SUCCESS"
	InvalidInput           Code = "INVALID_INPUT"
	Unauthorized           Code = "UNAUTHORIZED"
	LowAccuracy            Code = "LOW_ACCURACY"
	StaleFix               Code = "STALE_FIX"
	OutOfRange             Code = "OUT_OF_RANGE"
	OutsideZone            Code = "OUTSIDE_ZONE"
	NotUnlocked            Code = "NOT_UNLOCKED"
	GemUnavailable         Code = "GEM_UNAVAILABLE"
	AlreadyRated           Code = "ALREADY_RATED"
	IdempotencyConflict    Code = "IDEMPOTENCY_CONFLICT"
	RateLimited            Code = "RATE_LIMITED"
	ServiceUnavailable     Code = "SERVICE_UNAVAILABLE"
	InternalError          Code = "INTERNAL_ERROR"
	NotFound               Code = "NOT_FOUND"
	MethodNotAllowed       Code = "METHOD_NOT_ALLOWED"
	Forbidden              Code = "FORBIDDEN"
	Conflict               Code = "CONFLICT"
	UsernameTaken          Code = "USERNAME_TAKEN"
	EmailTaken             Code = "EMAIL_TAKEN"
	InvalidCurrentPassword Code = "INVALID_CURRENT_PASSWORD"
)
