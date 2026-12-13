// Package validation identifies input errors safe to report to clients.
package validation

type Error string

func (e Error) Error() string { return string(e) }
