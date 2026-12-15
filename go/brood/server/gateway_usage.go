package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"time"

	"brood.dev/go/brood/store"
)

type gatewayAgentKey struct{}

// Чтение прокси не зависит от парсера. Не задерживаем выдачу событий и не
// повторяем запись при двойном Close тела в ReverseProxy.
type meteredBody struct {
	io.ReadCloser
	store *store.Store
	uid   string
	meter gatewayMeter
}

func (b *meteredBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if b.store == nil {
		return n, err
	}
	b.meter.Write(p[:n])
	// После message_stop клиент может уйти, не дожидаясь EOF.
	if b.meter.stopped || err == io.EOF {
		if tokens, ok := b.meter.result(); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := b.store.RecordGatewayTokens(ctx, b.uid, tokens); err != nil {
				slog.Error("gateway token counters unavailable; request recorded without usage")
			}
		}
		b.store = nil
	}
	return n, err
}

type tokenFields struct {
	Input      *int64 `json:"input_tokens"`
	Output     *int64 `json:"output_tokens"`
	CacheRead  *int64 `json:"cache_read_input_tokens"`
	CacheWrite *int64 `json:"cache_creation_input_tokens"`
}

type gatewayMeter struct {
	stream, stopped, invalid bool
	buffer, data             []byte
	usage                    tokenFields
}

// В памяти не больше одного события SSE либо ограниченного JSON-ответа.
// Слишком большой или неполный ответ остаётся в числе запросов без данных.
func (m *gatewayMeter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 && !m.invalid && !m.stopped {
		part := p
		var line bool
		if m.stream {
			part, p, line = bytes.Cut(p, []byte{'\n'})
		} else {
			p = nil
		}
		if len(m.buffer)+len(m.data)+len(part) > agentLLMBodyLimit {
			m.invalid = true
			break
		}
		m.buffer = append(m.buffer, part...)
		if line {
			field := bytes.TrimSuffix(m.buffer, []byte("\r"))
			if len(field) == 0 && len(m.data) > 0 {
				m.event(m.data)
				m.data = m.data[:0]
			} else if data, ok := bytes.CutPrefix(field, []byte("data:")); ok {
				m.data = append(m.data, data...)
				m.data = append(m.data, '\n')
			}
			m.buffer = m.buffer[:0]
		}
	}
	return n, nil
}

func (m *gatewayMeter) event(data []byte) {
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Usage tokenFields `json:"usage"`
		} `json:"message"`
		Usage tokenFields `json:"usage"`
	}
	if json.Unmarshal(data, &e) != nil {
		m.invalid = true
		return
	}
	switch e.Type {
	case "message_start":
		m.usage = e.Message.Usage
		m.usage.Output = nil
	case "message_delta":
		// В начале шлюз может отдать заглушку, затем уточнить и вход, и кэш.
		// Счётчики накопительные, складывать дельты нельзя.
		if e.Usage.Input != nil {
			m.usage.Input = e.Usage.Input
		}
		if e.Usage.Output != nil {
			m.usage.Output = e.Usage.Output
		}
		if e.Usage.CacheRead != nil {
			m.usage.CacheRead = e.Usage.CacheRead
		}
		if e.Usage.CacheWrite != nil {
			m.usage.CacheWrite = e.Usage.CacheWrite
		}
	case "message_stop":
		m.stopped = true
	case "error":
		m.invalid = true
	}
}

func (m *gatewayMeter) result() (store.GatewayTokens, bool) {
	var t store.GatewayTokens
	if m.invalid || m.stream && !m.stopped {
		return t, false
	}
	if !m.stream {
		var msg struct {
			Usage tokenFields `json:"usage"`
			Type  string      `json:"type"`
		}
		if json.Unmarshal(m.buffer, &msg) != nil || msg.Type == "error" {
			return t, false
		}
		m.usage = msg.Usage
	}
	u := m.usage
	if u.Input == nil || u.Output == nil {
		return t, false
	}
	t.Input, t.Output = *u.Input, *u.Output
	if u.CacheRead != nil {
		t.CacheRead = *u.CacheRead
	}
	if u.CacheWrite != nil {
		t.CacheWrite = *u.CacheWrite
	}
	for _, v := range []int64{t.Input, t.Output, t.CacheRead, t.CacheWrite} {
		if v < 0 || v > math.MaxInt32 {
			return t, false
		}
	}
	// CLIProxyAPI синтезирует пару нулей и при отсутствии статистики.
	return t, t.Total() > 0
}
