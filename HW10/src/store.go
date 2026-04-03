package main

import "sync"

type VersionedValue struct {
	Value   string `json:"value"`
	Version int64  `json:"version"`
}

type Store struct {
	mu   sync.RWMutex
	data map[string]VersionedValue
}

func NewStore() *Store {
	return &Store{data: make(map[string]VersionedValue)}
}

func (s *Store) Get(key string) (VersionedValue, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	return v, ok
}

// Set stores the value only if the version is newer than existing.
func (s *Store) Set(key, value string, version int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, exists := s.data[key]
	if !exists || version > existing.Version {
		s.data[key] = VersionedValue{Value: value, Version: version}
	}
}

// SetAndVersion atomically stores a value with an incremented version number
// and returns the new version.
func (s *Store) SetAndVersion(key, value string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	newVersion := s.data[key].Version + 1
	s.data[key] = VersionedValue{Value: value, Version: newVersion}
	return newVersion
}
