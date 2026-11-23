package main

// favorites_test.go — bookmarks are keyed by connection, so the same table
// name on two connections does not collapse into one entry.

import "testing"

func TestFavoriteToggleAddsAndRemoves(t *testing.T) {
	m := newTestModel(t)
	if m.isFavorite("c1", "main", "users") {
		t.Fatal("a fresh model has a favourite")
	}
	m.toggleFavorite("c1", "main", "users")
	if !m.isFavorite("c1", "main", "users") {
		t.Fatal("the favourite was not added")
	}
	if m.settings.Favorites[0].Table != "users" {
		t.Fatalf("persisted favourite = %+v", m.settings.Favorites[0])
	}
	m.toggleFavorite("c1", "main", "users")
	if m.isFavorite("c1", "main", "users") {
		t.Fatal("the favourite was not removed")
	}
}

func TestFavoritesArePerConnection(t *testing.T) {
	m := newTestModel(t)
	m.toggleFavorite("c1", "main", "users")
	m.toggleFavorite("c2", "main", "users")
	if len(m.settings.Favorites) != 2 {
		t.Fatalf("two connections' same-named table gave %d entries", len(m.settings.Favorites))
	}
	m.toggleFavorite("c1", "main", "users")
	if m.isFavorite("c1", "main", "users") || !m.isFavorite("c2", "main", "users") {
		t.Fatal("removing one connection's favourite affected the other")
	}
}

func TestFavoriteLabelQualifiesTheConnection(t *testing.T) {
	m := newTestModel(t)
	// With one connection the label stays short; the schema is enough.
	m.conns["c1"] = nil
	m.activeKey = "c1"
	if got := m.favoriteLabel(favorite{Conn: "c1", Schema: "main", Table: "users"}); got != "main.users" {
		t.Fatalf("single-connection label = %q", got)
	}
	// With two connections the connection is part of the label.
	m.conns["c2"] = nil
	if got := m.favoriteLabel(favorite{Conn: "c1", Schema: "main", Table: "users"}); got != "c1 · main.users" {
		t.Fatalf("multi-connection label = %q", got)
	}
}

func TestOpenFavoriteMissingConnectionIsANoop(t *testing.T) {
	m := newTestModel(t)
	// No connection named c9: the request is refused, not panicked.
	m.openFavorite(favorite{Conn: "c9", Schema: "main", Table: "users"})
	if m.browseTable != "" {
		t.Fatal("a missing connection opened a table")
	}
}
