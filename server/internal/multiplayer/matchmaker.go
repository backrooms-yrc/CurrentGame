package multiplayer

import "sync"

type matchEntry struct {
	Session    *Session
	Mode       string
	MaxPlayers int
}

// Matchmaker queues players by game_id + mode and forms rooms when maxPlayers is reached.
type Matchmaker struct {
	mu     sync.Mutex
	queues map[string][]*matchEntry
}

func NewMatchmaker() *Matchmaker {
	return &Matchmaker{
		queues: make(map[string][]*matchEntry),
	}
}

func queueKey(gameID, mode string) string {
	if mode == "" {
		mode = "default"
	}
	return gameID + "::" + mode
}

// Enqueue adds a player to the queue. If enough players are waiting, pops a matched group.
func (m *Matchmaker) Enqueue(s *Session, mode string, maxPlayers int) []*Session {
	if maxPlayers < 2 {
		maxPlayers = 2
	}
	if maxPlayers > 16 {
		maxPlayers = 16
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	// Remove any existing entry for this UID first.
	m.removeLocked(s.UID)

	key := queueKey(s.GameID, mode)
	q := append(m.queues[key], &matchEntry{
		Session:    s,
		Mode:       mode,
		MaxPlayers: maxPlayers,
	})
	if len(q) >= maxPlayers {
		group := make([]*Session, 0, maxPlayers)
		for i := 0; i < maxPlayers; i++ {
			group = append(group, q[i].Session)
		}
		m.queues[key] = q[maxPlayers:]
		return group
	}
	m.queues[key] = q
	return nil
}

func (m *Matchmaker) Cancel(uid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeLocked(uid)
}

func (m *Matchmaker) removeLocked(uid string) {
	for key, q := range m.queues {
		var kept []*matchEntry
		for _, entry := range q {
			if entry.Session.UID != uid {
				kept = append(kept, entry)
			}
		}
		if len(kept) == 0 {
			delete(m.queues, key)
		} else {
			m.queues[key] = kept
		}
	}
}
