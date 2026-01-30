package p2p

import (
	"context"
	"fmt"
	
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	"github.com/libp2p/go-libp2p/p2p/transport/quic"
	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/multiformats/go-multiaddr"
)

// Node represents the P2P node
type Node struct {
	Host   host.Host
	DHT    *dht.IpfsDHT
	WebRTC *WebRTCManager
	Chat   *ChatManager
}

// NewNode creates a new libp2p host with QUIC, Noise, and DHT
func NewNode(ctx context.Context) (*Node, error) {
	// 1. Identity would normally be loaded from disk here to persist Peer ID.
	// For now, we generate a random identity each time.

	// 2. Create the libp2p Host
	h, err := libp2p.New(
		// Use QUIC for transport (UDP)
		libp2p.Transport(quic.NewTransport),
		
		// Use Noise for security
		libp2p.Security(noise.ID, noise.New),
		
		// Listen on a random available port on IPv4 and IPv6 (UDP for QUIC)
		libp2p.ListenAddrStrings(
			"/ip4/0.0.0.0/udp/0/quic-v1",
			"/ip6/::/udp/0/quic-v1",
		),
		
		// Configure with Public STUN servers for NAT Traversal
		libp2p.AddrsFactory(func(addrs []multiaddr.Multiaddr) []multiaddr.Multiaddr {
			return addrs
		}),
		
		// Setup basic NAT traversal (Hole Punching)
		libp2p.EnableHolePunching(),

		// Attempt to use UPnP/PMP to map ports on the router
		libp2p.NATPortMap(),

		// Enable Ping service
		libp2p.Ping(true),

		// ADVANCED: Privacy & Relay support
		// Enable Circuit Relay (v2) to allow others to relay through us (if public)
		// and for us to relay through others (if NAT'd).
		libp2p.EnableRelay(),
		// AutoRelay finds public relay nodes and sets up a reservation
		// so we can be reachable even behind strict NAT/Firewalls.
		libp2p.EnableAutoRelay(),
	)
	if err != nil {
		return nil, err
	}

	// 3. Initialize Kademlia DHT
	// We use ClientMode if we are behind a NAT and can't be reached directly,
	// but ServerMode is better for the network if we are reachable.
	// For now, we'll try to auto-detect or default to ModeAuto.
	// Bootstrap peers: default public IPFS nodes.
	kademliaDHT, err := dht.New(ctx, h, dht.Mode(dht.ModeAuto))
	if err != nil {
		return nil, err
	}

	// Bootstrap the DHT: connects to default public bootstrap peers
	if err := kademliaDHT.Bootstrap(ctx); err != nil {
		return nil, err
	}

	// Connect to bootstrap peers in background
	go func() {
		if err := connectToBootstrapPeers(ctx, h); err != nil {
			fmt.Printf("Bootstrap error: %v\n", err)
		}
	}()

	// 4. Initialize WebRTC Manager
	webrtcMgr := NewWebRTCManager()

	// Register Signaling Stream Handler
	h.SetStreamHandler(SignalingProtocol, webrtcMgr.HandleIncomingSignaling)

	// 5. Initialize GossipSub (PubSub)
	ps, err := pubsub.NewGossipSub(ctx, h)
	if err != nil {
		return nil, err
	}
	chatMgr := NewChatManager(ctx, ps, h.ID())

	// Setup mDNS for local discovery
	if err := setupMDNS(h); err != nil {
		return nil, err
	}

	return &Node{
		Host:   h,
		DHT:    kademliaDHT,
		WebRTC: webrtcMgr,
		Chat:   chatMgr,
	}, nil
}


// ProductionBootstrapPeers would be your own reliable nodes
var ProductionBootstrapPeers = []string{
	"/ip4/159.223.x.x/tcp/4001/p2p/12D3Koo...", // Example DigitalOcean Node
}

// connectToBootstrapPeers connects to the recommended ipfs bootstrap nodes
func connectToBootstrapPeers(ctx context.Context, h host.Host) error {
	peers := dht.DefaultBootstrapPeers
	// In production, we would merge or replace with ProductionBootstrapPeers
	// peers = append(peers, multiaddr.StringCast(ProductionBootstrapPeers...))

	for _, addr := range peers {
		pi, _ := peer.AddrInfoFromP2pAddr(addr)
		h.Connect(ctx, *pi)
	}
	return nil
}


// setupMDNS creates an mDNS discovery service
func setupMDNS(h host.Host) error {
	s := mdns.NewMdnsService(h, "filechat-p2p-service", &discoveryNotifee{h: h})
	return s.Start()
}

// discoveryNotifee gets notified when we find a new peer via mDNS
type discoveryNotifee struct {
	h host.Host
}

func (n *discoveryNotifee) HandlePeerFound(pi peer.AddrInfo) {
	fmt.Printf("mDNS found peer: %s\n", pi.ID.String())
	if err := n.h.Connect(context.Background(), pi); err != nil {
		fmt.Printf("Failed to connect to mDNS peer: %s\n", err)
	} else {
		fmt.Printf("Connected to stored peer via mDNS: %s\n", pi.ID.String())
	}
}

