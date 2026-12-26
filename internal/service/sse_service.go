package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"
)

// SSEEvent predstavlja strukturu poruke poslane prema klijentima
type SSEEvent struct {
	Type      string `json:"type"`    // npr. "users_updated", "assignment_added", "system_alert"
	Message   string `json:"message"` // opis za prikaz u obavijestima
	Payload   any    `json:"payload"` // podaci promjene
	Timestamp string `json:"timestamp"`
	Broj      uint64 `json:"broj"` // StanjeDogadaja.Broj nakon ove promjene
}

// OsvjezavaStranicu su događaji zbog kojih se otvorena stranica osvježi
// (initSSE u app.js); samo se oni broje
var OsvjezavaStranicu = []string{"users_updated", "user_deleted", "duty_added", "duty_revoked"}

// StanjeDogadaja je koliko je dosad bilo događaja koji osvježavaju stranicu.
// Stranica u pozadini nema vezu, pa po ovome zna je li nešto propustila.
// Broj vrijedi samo uz isto pokretanje programa.
type StanjeDogadaja struct {
	Pokretanje string `json:"pokretanje"`
	Broj       uint64 `json:"broj"`
}

// SSEBroker upravlja pretplatama i emitiranjem u stvarnom vremenu
type SSEBroker struct {
	mu      sync.RWMutex
	clients map[chan string]bool
	stanje  StanjeDogadaja
}

func NewSSEBroker() *SSEBroker {
	return &SSEBroker{
		clients: make(map[chan string]bool),
		stanje:  StanjeDogadaja{Pokretanje: fmt.Sprint(time.Now().UnixNano())},
	}
}

// Stanje je dosadašnji broj događaja koji osvježavaju stranicu
func (b *SSEBroker) Stanje() StanjeDogadaja {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.stanje
}

// zabroji ubroji događaj ako osvježava stranicu i vraća novi broj
func (b *SSEBroker) zabroji(vrsta string) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Contains(OsvjezavaStranicu, vrsta) {
		b.stanje.Broj++
	}
	return b.stanje.Broj
}

// Subscribe registrira novog povezanog klijenta (browser ili vanjski čvor)
func (b *SSEBroker) Subscribe() chan string {
	ch := make(chan string, 16)
	b.mu.Lock()
	b.clients[ch] = true
	b.mu.Unlock()
	return ch
}

// Unsubscribe odjavljuje klijenta
func (b *SSEBroker) Unsubscribe(ch chan string) {
	b.mu.Lock()
	delete(b.clients, ch)
	close(ch)
	b.mu.Unlock()
}

// Broadcast šalje događaj svim povezanim klijentima u djeliću sekunde
func (b *SSEBroker) Broadcast(eventType string, message string, payload any) {
	event := SSEEvent{
		Type:      eventType,
		Message:   message,
		Payload:   payload,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Broj:      b.zabroji(eventType),
	}

	data, err := json.Marshal(event)
	if err != nil {
		return
	}

	rawMsg := fmt.Sprintf("event: %s\ndata: %s\n\n", eventType, string(data))

	b.mu.RLock()
	defer b.mu.RUnlock()

	for ch := range b.clients {
		select {
		case ch <- rawMsg:
		default:
			// Ako klijent ne stiže primati, preskačemo kako ne bi blokirali ostale
		}
	}
}
