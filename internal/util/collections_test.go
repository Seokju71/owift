package util

import "testing"

func TestOrderedMap(t *testing.T) {
	m := NewOrderedMap[string, int]()
	m.Set("b", 2)
	m.Set("a", 1)
	m.Set("c", 3)
	m.Set("a", 10) // update preserves order

	keys := m.Keys()
	wantKeys := []string{"b", "a", "c"}
	if len(keys) != len(wantKeys) {
		t.Fatalf("len(keys) = %d, want %d", len(keys), len(wantKeys))
	}
	for i, k := range wantKeys {
		if keys[i] != k {
			t.Fatalf("keys[%d] = %q, want %q", i, keys[i], k)
		}
	}

	if v, ok := m.Get("a"); !ok || v != 10 {
		t.Fatalf("Get(a) = (%d, %v), want (10, true)", v, ok)
	}

	if !m.Delete("a") || m.Has("a") {
		t.Fatalf("Delete(a) failed")
	}
	if m.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", m.Len())
	}
}

func TestStack(t *testing.T) {
	s := NewStack[int]()
	if _, ok := s.Pop(); ok {
		t.Fatalf("Pop on empty stack should fail")
	}
	s.Push(1)
	s.Push(2)
	s.Push(3)

	if v, ok := s.Peek(); !ok || v != 3 {
		t.Fatalf("Peek() = (%d, %v), want (3, true)", v, ok)
	}
	if v, ok := s.Pop(); !ok || v != 3 {
		t.Fatalf("Pop() = (%d, %v), want (3, true)", v, ok)
	}
	if s.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", s.Len())
	}
}
