package core

// HealthResponseDTO is returned by the GET /health endpoint.
type HealthResponseDTO struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// ErrorDetailsResponseDTO is the standardized JSON error payload returned by all endpoints.
type ErrorDetailsResponseDTO struct {
	Code       string  `json:"code"`
	StatusCode int     `json:"status_code"`
	Message    string  `json:"message"`
	Details    *string `json:"details,omitempty"`
}

// SuccessResponseDTO is a generic success payload for mutating endpoints.
type SuccessResponseDTO struct {
	Success bool    `json:"success"`
	Message *string `json:"message,omitempty"`
}

// ClampPagination bounds limit to [1..100] (default 10) and offset to >= 0.
func ClampPagination(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 10
	} else if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// ComputeNextPage calculates nextOffset pointer and hasNext boolean given current offset, limit, and total.
func ComputeNextPage(offset, limit int, total int64) (*int, bool) {
	nextOffset := offset + limit
	hasNext := int64(nextOffset) < total
	if !hasNext {
		return nil, false
	}
	return &nextOffset, true
}
