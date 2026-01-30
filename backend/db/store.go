package db

import (
	"database/sql"
	"fmt"
	"log"
	
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type Contact struct {
	Username string `json:"username"`
	PeerID   string `json:"peer_id"`
}

func NewStore(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	// Create table if not exists
	query := `
	CREATE TABLE IF NOT EXISTS contacts (
		username TEXT PRIMARY KEY,
		peer_id TEXT NOT NULL
	);
	`
	if _, err := db.Exec(query); err != nil {
		return nil, fmt.Errorf("failed to create table: %w", err)
	}

	return &Store{db: db}, nil
}

func (s *Store) AddContact(c Contact) error {
	query := `INSERT OR REPLACE INTO contacts (username, peer_id) VALUES (?, ?)`
	_, err := s.db.Exec(query, c.Username, c.PeerID)
	return err
}

func (s *Store) GetContacts() ([]Contact, error) {
	rows, err := s.db.Query("SELECT username, peer_id FROM contacts")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []Contact
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.Username, &c.PeerID); err != nil {
			return nil, err
		}
		contacts = append(contacts, c)
	}
	return contacts, nil
}

func (s *Store) Close() {
	if s.db != nil {
		s.db.Close()
	}
}
