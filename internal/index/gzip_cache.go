package index

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"sync"
)

type trialGzipCache struct {
	ir       []byte
	timeline []byte
	changes  []byte
}

var indexGzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

func encodeGzippedJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	gz := indexGzipWriterPool.Get().(*gzip.Writer)
	gz.Reset(&buf)
	err := json.NewEncoder(gz).Encode(v)
	closeErr := gz.Close()
	gz.Reset(io.Discard)
	indexGzipWriterPool.Put(gz)
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return buf.Bytes(), nil
}

// GetGzippedIR returns cached pre-gzipped JSON bytes for a trial's IR, encoding once on first access.
func (m *Manager) GetGzippedIR(trialID string) ([]byte, bool, error) {
	m.mu.RLock()
	if entry := m.gzipCache[trialID]; entry != nil && len(entry.ir) > 0 {
		b := entry.ir
		m.mu.RUnlock()
		return b, true, nil
	}
	rec, ok := m.trials[trialID]
	m.mu.RUnlock()
	if !ok {
		return nil, false, nil
	}

	b, err := encodeGzippedJSON(rec.IR)
	if err != nil {
		return nil, true, err
	}

	m.mu.Lock()
	if cur, exists := m.trials[trialID]; exists && cur == rec {
		entry := m.gzipCache[trialID]
		if entry == nil {
			entry = &trialGzipCache{}
			m.gzipCache[trialID] = entry
		}
		if len(entry.ir) == 0 {
			entry.ir = b
		} else {
			b = entry.ir
		}
	}
	m.mu.Unlock()
	return b, true, nil
}

// GetGzippedTimeline returns cached pre-gzipped JSON bytes for a trial's timeline report.
func (m *Manager) GetGzippedTimeline(trialID string) ([]byte, bool, error) {
	m.mu.RLock()
	if entry := m.gzipCache[trialID]; entry != nil && len(entry.timeline) > 0 {
		b := entry.timeline
		m.mu.RUnlock()
		return b, true, nil
	}
	tl, ok := m.timelines[trialID]
	m.mu.RUnlock()
	if !ok {
		return nil, false, nil
	}

	b, err := encodeGzippedJSON(tl)
	if err != nil {
		return nil, true, err
	}

	m.mu.Lock()
	if cur, exists := m.timelines[trialID]; exists && cur == tl {
		entry := m.gzipCache[trialID]
		if entry == nil {
			entry = &trialGzipCache{}
			m.gzipCache[trialID] = entry
		}
		if len(entry.timeline) == 0 {
			entry.timeline = b
		} else {
			b = entry.timeline
		}
	}
	m.mu.Unlock()
	return b, true, nil
}

// GetGzippedChanges returns cached pre-gzipped JSON bytes for a trial's file changes report.
func (m *Manager) GetGzippedChanges(trialID string) ([]byte, bool, error) {
	m.mu.RLock()
	if entry := m.gzipCache[trialID]; entry != nil && len(entry.changes) > 0 {
		b := entry.changes
		m.mu.RUnlock()
		return b, true, nil
	}
	rec, exists := m.trials[trialID]
	rep := m.changes[trialID]
	m.mu.RUnlock()
	if !exists {
		return nil, false, nil
	}
	if rep == nil {
		var ok bool
		rep, ok = m.GetChanges(trialID)
		if !ok {
			return nil, false, nil
		}
	}

	b, err := encodeGzippedJSON(rep)
	if err != nil {
		return nil, true, err
	}

	m.mu.Lock()
	if cur, stillExists := m.trials[trialID]; stillExists && cur == rec {
		entry := m.gzipCache[trialID]
		if entry == nil {
			entry = &trialGzipCache{}
			m.gzipCache[trialID] = entry
		}
		if len(entry.changes) == 0 {
			entry.changes = b
		} else {
			b = entry.changes
		}
	}
	m.mu.Unlock()
	return b, true, nil
}
