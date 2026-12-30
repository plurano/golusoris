// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package cdc_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/plurano/golusoris/db/cdc"
)

func TestDefaultConfig(t *testing.T) {
	t.Parallel()
	d := cdc.DefaultConfig()
	require.Equal(t, "golusoris", d.Slot)
	require.Equal(t, "golusoris", d.Publication)
	require.Equal(t, 10, d.StandbyHz)
	require.Equal(t, time.Second, d.ReconnectDelay)
	require.Empty(t, d.DSN)
}

func TestOpConstants(t *testing.T) {
	t.Parallel()
	ops := []cdc.Op{cdc.OpInsert, cdc.OpUpdate, cdc.OpDelete, cdc.OpTruncate}
	seen := map[cdc.Op]struct{}{}
	for _, op := range ops {
		require.NotEmpty(t, op)
		_, dup := seen[op]
		require.False(t, dup, "duplicate Op value: %s", op)
		seen[op] = struct{}{}
	}
}
