package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

const maxJSONBytes = 1 << 20

var errInvalidJSON = errors.New("invalid request body")

// DecodeJSON accepts one DTO, including its Gin validation tags. It leaves
// binary uploads, signed webhook bodies and smaller per-route limits intact.
func DecodeJSON(c *gin.Context, dst any) error {
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBytes))
	if err != nil {
		return err
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return io.EOF
	}
	if data[0] != '{' || json.Unmarshal(data, dst) != nil || binding.Validator.ValidateStruct(dst) != nil {
		return errInvalidJSON
	}
	return nil
}

// BindJSON handles request failures for endpoints with the common error contract.
func BindJSON(c *gin.Context, dst any) bool {
	return bindJSON(c, dst, false)
}

// BindOptionalJSON allows an empty body, but still validates any supplied DTO.
func BindOptionalJSON(c *gin.Context, dst any) bool {
	return bindJSON(c, dst, true)
}

func bindJSON(c *gin.Context, dst any, optional bool) bool {
	err := DecodeJSON(c, dst)
	if err == nil || (optional && errors.Is(err, io.EOF)) {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		Fail(c, http.StatusRequestEntityTooLarge, "request_too_large", "Request body too large")
	} else {
		Fail(c, http.StatusBadRequest, "invalid_request", "Invalid request body")
	}
	return false
}
