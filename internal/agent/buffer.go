package agent

import (
	"sync/atomic"

	"sre_agent/internal/common"
)

type Buffer struct {
	ch      chan common.Metric
	dropped atomic.Uint64
}

func NewBuffer(capacity int) *Buffer {
	return &Buffer{ch: make(chan common.Metric, capacity)}
}

func (b *Buffer) Add(metric common.Metric) {
	select {
	case b.ch <- metric:
	default:
		b.dropped.Add(1)
	}
}

func (b *Buffer) Drain(max int) []common.Metric {
	if max <= 0 {
		return nil
	}
	items := make([]common.Metric, 0, max)
	for len(items) < max {
		select {
		case item := <-b.ch:
			items = append(items, item)
		default:
			return items
		}
	}
	return items
}

func (b *Buffer) Len() int {
	return len(b.ch)
}

func (b *Buffer) Dropped() uint64 {
	return b.dropped.Load()
}
