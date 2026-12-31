// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package grpc

import (
	"context"
	"log/slog"
)

// servedAddrHandler sends the address of the "grpc: serving" record, so no test reserves and releases a port.
type servedAddrHandler struct{ addrs chan string }

// Enabled accepts every level.
func (servedAddrHandler) Enabled(context.Context, slog.Level) bool { return true }

// Handle forwards the first bound address and never blocks the server.
func (h servedAddrHandler) Handle(_ context.Context, record slog.Record) error {
	if record.Message != "grpc: serving" {
		return nil
	}
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != "addr" {
			return true
		}
		select {
		case h.addrs <- attr.Value.String():
		default:
		}
		return false
	})
	return nil
}

// WithAttrs keeps the handler, because no test reads added attributes.
func (h servedAddrHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

// WithGroup keeps the handler, because no test reads groups.
func (h servedAddrHandler) WithGroup(string) slog.Handler { return h }

// ServedAddr returns a logger and the channel that receives the address the server is bound to.
func ServedAddr() (*slog.Logger, <-chan string) {
	addrs := make(chan string, 1)
	return slog.New(servedAddrHandler{addrs: addrs}), addrs
}
