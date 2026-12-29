// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package metricdef

import (
	"context"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/plurano/golusoris/k8s/metrics/prom"
)

type counterSink interface {
	add(context.Context, float64, []string) error
}

type histogramSink interface {
	observe(context.Context, float64, []string) error
}

type prometheusCounter struct {
	vec *prometheus.CounterVec
}

func (s prometheusCounter) add(ctx context.Context, v float64, values []string) error {
	m, err := s.vec.GetMetricWithLabelValues(values...)
	if err != nil {
		return fmt.Errorf("get series: %w", err)
	}
	if adder, ok := m.(prometheus.ExemplarAdder); ok {
		if ex := prom.ExemplarLabels(ctx); ex != nil {
			adder.AddWithExemplar(v, ex)
			return nil
		}
	}
	m.Add(v)
	return nil
}

type prometheusHistogram struct {
	vec *prometheus.HistogramVec
}

func (s prometheusHistogram) observe(ctx context.Context, v float64, values []string) error {
	m, err := s.vec.GetMetricWithLabelValues(values...)
	if err != nil {
		return fmt.Errorf("get series: %w", err)
	}
	prom.ObserveWithExemplar(ctx, m, v)
	return nil
}
