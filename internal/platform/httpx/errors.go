// Package httpx holds the HTTP conventions shared by every module: the error
// envelope, JSON helpers and the standard middleware.
package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
)

// Error is the single error shape of the API: {"error":{"code","message","fields","request_id"}}.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Constructors for the codes every module uses.
func Validation(message string, fields map[string]string) *Error {
	return &Error{http.StatusUnprocessableEntity, "validation_failed", message, fields}
}
func NotFound() *Error {
	return &Error{http.StatusNotFound, "not_found", "not found", nil}
}
func Forbidden(message string) *Error {
	return &Error{http.StatusForbidden, "forbidden", message, nil}
}
func Unauthorized() *Error {
	return &Error{http.StatusUnauthorized, "unauthorized", "sign in required", nil}
}

// Unavailable says something this call depends on, such as a model, did not answer.
func Unavailable(message string) *Error {
	return &Error{http.StatusServiceUnavailable, "unavailable", message, nil}
}
func Conflict(message string, fields map[string]string) *Error {
	return &Error{http.StatusConflict, "conflict", message, fields}
}

// WriteError writes err as the envelope. Unknown errors become a 500 with no detail.
func WriteError(w http.ResponseWriter, err error) {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{http.StatusInternalServerError, "internal", "internal error", nil}
	}
	fields := e.Fields
	if fields == nil {
		fields = map[string]string{}
	}
	body := map[string]any{"code": e.Code, "message": e.Message, "fields": fields, "field_details": FieldDetails(fields)}
	// The request id middleware has already put the id on the response. Repeating it in the body lets a
	// person quote it from an error message, and lets support find the log line without asking for headers.
	if id := w.Header().Get("X-Request-ID"); id != "" {
		body["request_id"] = id
	}
	WriteJSON(w, e.Status, map[string]any{"error": body})
}

// WriteJSON writes v with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Decode reads a JSON body of at most 1 MiB and rejects unknown fields.
func Decode(r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return Validation("invalid request body", map[string]string{"body": err.Error()})
	}
	return nil
}

// Handler is an http handler that returns an error instead of writing it.
type Handler func(http.ResponseWriter, *http.Request) error

// Wrap turns a Handler into an http.HandlerFunc that writes the error envelope.
func Wrap(h Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			WriteError(w, err)
		}
	}
}

// Opt is an optional JSON field that tells "absent" from "null".
// Set is false when the key was missing, true when it was present (even as null).
type Opt[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON records that the key was present.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// FieldDetail is what is wrong with one field, as a code a client can rely on. The message beside it is for people
// and may be reworded; the code and the limit are not.
type FieldDetail struct {
	Code  string `json:"code"`
	Limit int    `json:"limit,omitempty"`
}

var (
	requiredMax = regexp.MustCompile(`^required, at most (\d+) characters$`)
	tooLong     = regexp.MustCompile(`^at most (\d+) characters$`)
)

// FieldDetails gives each field's message a stable code: taken, required, required_max, too_long, too_large, or
// invalid for anything else. Codes are derived here, in one place, from the phrases the modules use.
func FieldDetails(fields map[string]string) map[string]FieldDetail {
	out := make(map[string]FieldDetail, len(fields))
	for name, msg := range fields {
		d := FieldDetail{Code: "invalid"}
		switch {
		case msg == "taken":
			d.Code = "taken"
		case msg == "required":
			d.Code = "required"
		case msg == "at most 1 MiB":
			d.Code = "too_large"
		default:
			if m := requiredMax.FindStringSubmatch(msg); m != nil {
				d.Code = "required_max"
				d.Limit, _ = strconv.Atoi(m[1])
			} else if m := tooLong.FindStringSubmatch(msg); m != nil {
				d.Code = "too_long"
				d.Limit, _ = strconv.Atoi(m[1])
			}
		}
		out[name] = d
	}
	return out
}
