package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/filechat/backend/db"
	"github.com/filechat/backend/p2p"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
)

type ConnectRequest struct {
	Multiaddr string `json:"multiaddr"`
}

type AnnounceRequest struct {
	Username string `json:"username"`
}

type CallRequest struct {
	PeerID string `json:"peer_id"`
}

type TransferRequest struct {
	PeerID   string `json:"peer_id"`
	FilePath string `json:"file_path"`
}

type RoomRequest struct {
	RoomName string `json:"room_name"`
}

type ChatMessageRequest struct {
	RoomName string `json:"room_name"`
	Content  string `json:"content"`
}


func main() {
	fmt.Println("Starting FileChat P2P Node...")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle system signals for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Initialize the P2P node
	node, err := p2p.NewNode(ctx)
	if err != nil {
		log.Fatalf("Failed to create p2p node: %v", err)
	}

	// Initialize Database
	store, err := db.NewStore("contacts.db")
	if err != nil {
		log.Printf("Failed to initialize database: %v", err)
	} else {
		defer store.Close()
	}

	fmt.Printf("Node started. Peer ID: %s\n", node.Host.ID().String())
	fmt.Println("Listening addresses:")
	for _, addr := range node.Host.Addrs() {
		fmt.Printf(" - %s/p2p/%s\n", addr, node.Host.ID().String())
	}

	// Start HTTP Server for Frontend communication
	http.HandleFunc("/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*") // Development only
		info := map[string]interface{}{
			"peer_id": node.Host.ID().String(),
			"addrs":   node.Host.Addrs(),
		}
		json.NewEncoder(w).Encode(info)
	})

	http.HandleFunc("/connect", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == "OPTIONS" {
			return
		}
		
		var req ConnectRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		// Connect logic would go here. For now just print.
		fmt.Printf("Received connect request to: %s\n", req.Multiaddr)
		
		// In a real impl, we'd parse multiaddr and node.Host.Connect()
		// For Phase 1 check, we just acknowledge.
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "Connecting..."})
	})

	http.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == "OPTIONS" {
			return
		}

		var req AnnounceRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		go func() {
			if err := node.Announce(ctx, req.Username); err != nil {
				log.Printf("Failed to announce username: %v", err)
			} else {
				// Start background re-providing
				node.StartReProviding(ctx, req.Username)
			}
		}()

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "Announcing " + req.Username + " (and started background replication)..."})
	})

	http.HandleFunc("/lookup", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		username := r.URL.Query().Get("username")
		if username == "" {
			http.Error(w, "missing username", http.StatusBadRequest)
			return
		}

		// Lookup in DHT
		info, latency, err := node.Find(ctx, username)
		if err != nil {
			http.Error(w, fmt.Sprintf("Lookup failed: %v", err), http.StatusNotFound)
			return
		}

		json.NewEncoder(w).Encode(map[string]interface{}{
			"id":         info.ID.String(),
			"addrs":      info.Addrs,
			"latency_ms": latency.Milliseconds(),
		})
	})

	http.HandleFunc("/call", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == "OPTIONS" {
			return
		}

		var req CallRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		go func() {
			fmt.Printf("Initiating call to %s...\n", req.PeerID)
			if err := node.Call(ctx, req.PeerID); err != nil {
				log.Printf("Call failed: %v", err)
			}
		}()

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "Calling " + req.PeerID + "..."})
	})

	http.HandleFunc("/transfer", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == "OPTIONS" {
			return
		}

		var req TransferRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		go func() {
			// Find PeerID
			pid, err := peer.Decode(req.PeerID)
			if err != nil {
				log.Printf("Invalid Peer ID: %v", err)
				return
			}

			fmt.Printf("Initiating transfer to %s (%s)...\n", req.PeerID, req.FilePath)
			if err := node.WebRTC.SendFile(pid, req.FilePath); err != nil {
				log.Printf("Transfer failed: %v", err)
			}
		}()

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "Transferring..."})
	})

		json.NewEncoder(w).Encode(map[string]string{"status": "Transferring..."})
	})

	http.HandleFunc("/contacts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == "OPTIONS" {
			return
		}

		if store == nil {
			http.Error(w, "Database not initialized", http.StatusInternalServerError)
			return
		}

		if r.Method == "GET" {
			contacts, err := store.GetContacts()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			json.NewEncoder(w).Encode(contacts)
			return
		}

		if r.Method == "POST" {
			var c db.Contact
			if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err := store.AddContact(c); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			json.NewEncoder(w).Encode(map[string]string{"status": "Saved"})
			return
		}
	})

	http.HandleFunc("/rooms/join", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == "OPTIONS" {
			return
		}
		
		var req RoomRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		go func() {
			// 1. Announce presence in room
			if err := node.AnnounceRoom(ctx, req.RoomName); err != nil {
				log.Printf("Failed to join room: %v", err)
				return
			}
			node.StartReProviding(ctx, "room:"+req.RoomName)

			// Join Chat (GossipSub)
			if err := node.Chat.JoinChatRoom(req.RoomName); err != nil {
				log.Printf("Failed to join chat: %v", err)
			}

			// 2. Find other peers
			peers, err := node.FindRoomPeers(ctx, req.RoomName)
			if err != nil {
				fmt.Printf("No other peers in room yet.\n")
				return
			}

			// 3. Connect/Call all found peers (Mesh)
			for _, p := range peers {
				fmt.Printf("Found peer in room: %s. Connecting...\n", p.ID)
				// Add to peerstore
				node.Host.Peerstore().AddAddrs(p.ID, p.Addrs, peerstore.PermanentAddrTTL)
				
				// Initiate Call
				if err := node.Call(ctx, p.ID.String()); err != nil {
					log.Printf("Failed to call peer %s: %v", p.ID, err)
				}
			}
		}()

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "Joined room " + req.RoomName + ". Connecting to peers..."})
	})

	http.HandleFunc("/chat/send", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == "OPTIONS" {
			return
		}
		var req ChatMessageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := node.Chat.SendMessage(ctx, req.RoomName, req.Content); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	http.HandleFunc("/chat/messages", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		msgs := node.Chat.GetMessages()
		json.NewEncoder(w).Encode(msgs)
	})

	// Run HTTP server in a goroutine



	go func() {
		fmt.Println("HTTP Control Server listening on :12345")
		if err := http.ListenAndServe(":12345", nil); err != nil {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	// Wait for shutdown signal

	<-sigChan
	fmt.Println("\nShutting down...")
	
	if err := node.Host.Close(); err != nil {
		log.Printf("Error closing host: %v", err)
	}
}
