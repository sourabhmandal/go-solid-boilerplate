package middleware

import (
	"log"
	"net/http"
	"runtime/debug"

	"sambhav-support-chat/internal/core"

	"github.com/gin-gonic/gin"
)

// RecoveryMiddleware recovers from panics and formats the response as a standardized
// ErrorDetailsResponseDTO without leaking stack traces to clients.
func RecoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				stack := string(debug.Stack())
				log.Printf("[PANIC] recovered=%v\n%s", r, stack)
				core.RespondWithAppError(c, core.NewAppError("INTERNAL_SERVER_ERROR", http.StatusInternalServerError, "An unexpected internal error occurred"))
			}
		}()
		c.Next()
	}
}
