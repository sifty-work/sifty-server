package apperr

type Invalid struct{ Message string }

func (e Invalid) Error() string { return e.Message }

type NotFound struct{ Message string }

func (e NotFound) Error() string { return e.Message }

type Gone struct{ Message string }

func (e Gone) Error() string { return e.Message }

type Conflict struct{ Message string }

func (e Conflict) Error() string { return e.Message }

type Busy struct{ Message string }

func (e Busy) Error() string { return e.Message }

type Unauthorized struct {
	Message   string
	NoAccount bool
}

func (e Unauthorized) Error() string { return e.Message }

type TooManyRequests struct {
	Message    string
	RetryAfter int
}

func (e TooManyRequests) Error() string { return e.Message }

type Forbidden struct{ Message string }

func (e Forbidden) Error() string { return e.Message }

func (e Forbidden) Sentence() string { return e.Message }

func (e Forbidden) Final() bool { return true }

type ServiceUnavailable struct{ Message string }

func (e ServiceUnavailable) Error() string { return e.Message }

type BadGateway struct {
	Message string
	Err     error
}

func (e BadGateway) Error() string { return e.Message }
