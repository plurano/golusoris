// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package grpc_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"google.golang.org/grpc"

	"github.com/plurano/golusoris/core/config"
	ourgrpc "github.com/plurano/golusoris/grpc"
)

func TestDefaultConfig(t *testing.T) {
	t.Parallel()
	d := ourgrpc.DefaultConfig()
	require.Equal(t, ":9090", d.Listen)
	require.Equal(t, 4<<20, d.MaxRecvSize)
	require.Equal(t, 4<<20, d.MaxSendSize)
}

func TestConnFactory_Dial_validTarget(t *testing.T) {
	t.Parallel()
	f := ourgrpc.NewConnFactory()
	// grpc.NewClient with insecure creds should succeed for a valid address
	// (connection is lazy — it doesn't dial until the first RPC).
	conn, err := f.Dial(context.Background(), "localhost:50051")
	require.NoError(t, err)
	require.NotNil(t, conn)
	require.NoError(t, conn.Close())
}

// TestModule_StartsAndStops boots the grpc Module via fxtest to cover
// loadConfig, withDefaults, newServer, and newConnFactory.
func TestModule_StartsAndStops(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{})
	require.NoError(t, err)

	app := fxtest.New(
		t,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(func() *slog.Logger { return slog.New(slog.DiscardHandler) }),
		ourgrpc.Module,
		// Ephemeral port: the default :9090 may be held by a parallel test or another process.
		fx.Decorate(func(c ourgrpc.Config) ourgrpc.Config { c.Listen = "127.0.0.1:0"; return c }),
		fx.Invoke(func(*grpc.Server) {}),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, app.Start(ctx))
	require.NoError(t, app.Stop(ctx))
}

// TestModule_AcceptsProvidedServerOption checks an app-supplied ServerOption
// (here a custom unary interceptor) flows through the fx group into the server,
// and the module starts + stops (exercising the bounded hard-stop) cleanly.
func TestModule_AcceptsProvidedServerOption(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{})
	require.NoError(t, err)

	interceptor := func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		return h(ctx, req)
	}
	app := fxtest.New(
		t,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(func() *slog.Logger { return slog.New(slog.DiscardHandler) }),
		ourgrpc.Module,
		// Ephemeral port so this parallel test doesn't collide on :9090.
		fx.Decorate(func(c ourgrpc.Config) ourgrpc.Config { c.Listen = ":0"; return c }),
		ourgrpc.ProvideServerOption(grpc.ChainUnaryInterceptor(interceptor)),
		fx.Invoke(func(*grpc.Server) {}),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, app.Start(ctx))
	require.NoError(t, app.Stop(ctx))
}
