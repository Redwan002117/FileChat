package p2p

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/multiformats/go-multihash"
	"github.com/ipfs/boxo/ipns"
	cid "github.com/ipfs/go-cid"
)

// Announce announces a username to the DHT
// It uses content routing: Username -> PeerID
// Ideally we would use IPNS for mutable records, but for Phase 2 "Phonebook",
// hashing the username to a CID and providing it is a simple Kademlia pattern.
func (n *Node) Announce(ctx context.Context, username string) error {
	// 1. Create a Key from the Username
	c, err := usernameToCid(username)
	if err != nil {
		return err
	}

	fmt.Printf("Announcing username '%s' (CID: %s)...\n", username, c.String())

	// 2. Provide the key in the DHT
	// This tells the network "I have content for this key" (which effectively maps Key -> Me)
	return n.DHT.Provide(ctx, c, true)
}

// StartReProviding periodically re-announces the username to the DHT
// This handles node churn by ensuring the record is kept alive.
func (n *Node) StartReProviding(ctx context.Context, username string) {
	ticker := time.NewTicker(15 * time.Minute)
	go func() {
		for {
			select {
			case <-ticker.C:
				if err := n.Announce(ctx, username); err != nil {
					fmt.Printf("Failed to re-provide %s: %v\n", username, err)
				}
			case <-ctx.Done():
				ticker.Stop()
				return
			}
		}
	}()
}

// AnnounceRoom announces presence in a specific room (Multi-party)
// We use a prefix "room:" to distinguish from usernames
func (n *Node) AnnounceRoom(ctx context.Context, roomName string) error {
	return n.Announce(ctx, "room:"+roomName)
}

// FindRoomPeers looks up peers in a specific room
func (n *Node) FindRoomPeers(ctx context.Context, roomName string) ([]peer.AddrInfo, error) {
	c, err := usernameToCid("room:" + roomName)
	if err != nil {
		return nil, err
	}

	fmt.Printf("Searching for peers in room '%s'...\n", roomName)
	
	ctxWithTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var peers []peer.AddrInfo
	providers := n.DHT.FindProvidersAsync(ctxWithTimeout, c, 10) // Find up to 10 peers

	for p := range providers {
		if p.ID == "" || p.ID == n.Host.ID() {
			continue
		}
		peers = append(peers, p)
	}

	if len(peers) == 0 {
		return nil, fmt.Errorf("no peers found in room")
	}
	return peers, nil
}

// Find looks up peers that provide a specific username
// Returns the peer info and the latency duration of the lookup
func (n *Node) Find(ctx context.Context, username string) (peer.AddrInfo, time.Duration, error) {
	start := time.Now()
	c, err := usernameToCid(username)
	if err != nil {
		return peer.AddrInfo{}, 0, err
	}

	fmt.Printf("Looking up username '%s' (CID: %s)...\n", username, c.String())

	// FindProviders searches for peers who have announced this key
	providers := n.DHT.FindProvidersAsync(ctx, c, 1)
	
	select {
	case p, ok := <-providers:
		if !ok {
			return peer.AddrInfo{}, time.Since(start), fmt.Errorf("no providers found for %s", username)
		}
		if p.ID == "" {
			return peer.AddrInfo{}, time.Since(start), fmt.Errorf("found empty peer ID")
		}
		return p, time.Since(start), nil
	case <-ctx.Done():
		return peer.AddrInfo{}, time.Since(start), ctx.Err()
	case <-time.After(10 * time.Second):
		return peer.AddrInfo{}, time.Since(start), fmt.Errorf("timeout finding user")
	}
}

// Helper: Convert string username to a CID (Content Identifier)
// We treat the username hash as the content multihash.
func usernameToCid(username string) (cid.Cid, error) {
	// Hash the username
	hash := sha256.Sum256([]byte(username))
	
	// Create a multihash
	mh, err := multihash.Encode(hash[:], multihash.SHA2_256)
	if err != nil {
		return cid.Undef, err
	}

	// Create a CID (Version 1, Raw codec)
	return cid.NewCidV1(cid.Raw, mh), nil
}
