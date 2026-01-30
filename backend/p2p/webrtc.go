package p2p

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"
)

const (
	SignalingProtocol = "/filechat/signaling/1.0.0"
	ChunkSize         = 16 * 1024 // 16KB
)

type WebRTCManager struct {
	api             *webrtc.API
	peerConnections map[peer.ID]*webrtc.PeerConnection
	pcMutex         sync.RWMutex
}

func NewWebRTCManager() *WebRTCManager {
	// Create a clear MediaEngine to configure codecs
	m := &webrtc.MediaEngine{}

	// 1. Register Codecs (Opus for Audio, VP9 for Video)
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"},
		PayloadType:        111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		log.Printf("Failed to register Opus: %v", err)
	}

	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP9, ClockRate: 90000, SDPFmtpLine: "profile-id=0"},
		PayloadType:        98,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		log.Printf("Failed to register VP9: %v", err)
	}

	// 2. Create Interceptor Registry (NACK, PLI, TWCC for jitter/loss)
	i := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, i); err != nil {
		log.Printf("Failed to register default interceptors: %v", err)
	}

	// Create the API object with the MediaEngine and InterceptorRegistry
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(i))

	return &WebRTCManager{
		api:             api,
		peerConnections: make(map[peer.ID]*webrtc.PeerConnection),
	}
}

// SDP signaling message exchanged over libp2p stream
type SignalMessage struct {
	Type string `json:"type"` // "offer", "answer", "candidate"
	SDP  string `json:"sdp,omitempty"`
}

// HandleIncomingSignaling handles streams initiated by other peers for WebRTC signaling
func (w *WebRTCManager) HandleIncomingSignaling(s network.Stream) {
	defer s.Close()
	fmt.Printf("Received new signaling stream from %s\n", s.Conn().RemotePeer())

	// Read the Offer
	var msg SignalMessage
	if err := json.NewDecoder(s).Decode(&msg); err != nil {
		log.Printf("Failed to decode offer: %v", err)
		return
	}

	if msg.Type != "offer" {
		log.Printf("Expected offer, got %s", msg.Type)
		return
	}

	// Create a new PeerConnection
	// Using public STUN servers
	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{
				URLs: []string{"stun:stun.l.google.com:19302"},
			},
		},
	}

	peerConnection, err := w.api.NewPeerConnection(config)
	if err != nil {
		log.Printf("Failed to create peer connection: %v", err)
		return
	}
	defer func() {
		if err := peerConnection.Close(); err != nil {
			log.Printf("Error closing peer connection: %v", err)
		}
	}()

	// Handle ICE connection state changes
	peerConnection.OnICEConnectionStateChange(func(connectionState webrtc.ICEConnectionState) {
		fmt.Printf("ICE Connection State has changed: %s\n", connectionState.String())
	})

	// Handle Incoming Data Channels (File Transfer)
	peerConnection.OnDataChannel(func(d *webrtc.DataChannel) {
		fmt.Printf("New DataChannel %s %d\n", d.Label(), d.ID())
		w.handleDataChannel(d)
	})

	// Store PeerConnection
	w.pcMutex.Lock()
	rPeer := s.Conn().RemotePeer()
	w.peerConnections[rPeer] = peerConnection
	w.pcMutex.Unlock()

	// Set the remote SessionDescription (Offer)
	offer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  msg.SDP,
	}
	if err := peerConnection.SetRemoteDescription(offer); err != nil {
		log.Printf("Failed to set remote description: %v", err)
		return
	}

	// Create an Answer
	answer, err := peerConnection.CreateAnswer(nil)
	if err != nil {
		log.Printf("Failed to create answer: %v", err)
		return
	}

	// Sets the LocalDescription, and starts our UDP candidates
	if err := peerConnection.SetLocalDescription(answer); err != nil {
		log.Printf("Failed to set local description: %v", err)
		return
	}

	// Send the Answer back over the stream
	resp := SignalMessage{
		Type: "answer",
		SDP:  answer.SDP,
	}
	if err := json.NewEncoder(s).Encode(resp); err != nil {
		log.Printf("Failed to send answer: %v", err)
		return
	}

	// Block until PeerConnection is closed (or do something useful)
	// In a real app we would manage this connection lifecycle better.
	select {}
}

// Call initiates a WebRTC connection to a peer
func (n *Node) Call(ctx context.Context, peerIDStr string) error {
	targetPeerID, err := peer.Decode(peerIDStr)
	if err != nil {
		return err
	}

	// 1. Open a stream for signaling
	s, err := n.Host.NewStream(ctx, targetPeerID, SignalingProtocol)
	if err != nil {
		return fmt.Errorf("failed to open signaling stream: %w", err)
	}
	defer s.Close()

	// 2. Create PeerConnection
	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{
				URLs: []string{"stun:stun.l.google.com:19302"},
			},
		},
	}
	
	// Create a new PeerConnection
	peerConnection, err := n.WebRTC.api.NewPeerConnection(config)
	if err != nil {
		return err
	}

	peerConnection.OnICEConnectionStateChange(func(connectionState webrtc.ICEConnectionState) {
		fmt.Printf("ICE Connection State has changed: %s\n", connectionState.String())
	})

	// Handle Incoming Data Channels (File Transfer)
	peerConnection.OnDataChannel(func(d *webrtc.DataChannel) {
		fmt.Printf("New DataChannel %s %d\n", d.Label(), d.ID())
		n.WebRTC.handleDataChannel(d)
	})

	// Store PeerConnection
	n.WebRTC.pcMutex.Lock()
	n.WebRTC.peerConnections[targetPeerID] = peerConnection
	n.WebRTC.pcMutex.Unlock()

	// 3. Create Offer
	offer, err := peerConnection.CreateOffer(nil)
	if err != nil {
		return err
	}
	if err := peerConnection.SetLocalDescription(offer); err != nil {
		return err
	}

	// 4. Send Offer
	msg := SignalMessage{
		Type: "offer",
		SDP:  offer.SDP,
	}
	if err := json.NewEncoder(s).Encode(msg); err != nil {
		return err
	}

	// 5. Wait for Answer
	var answerMsg SignalMessage
	if err := json.NewDecoder(s).Decode(&answerMsg); err != nil {
		return fmt.Errorf("failed to read answer: %w", err)
	}

	if answerMsg.Type != "answer" {
		return fmt.Errorf("expected answer, got %s", answerMsg.Type)
	}

	// 6. Set Remote Description
	answer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  answerMsg.SDP,
	}
	if err := peerConnection.SetRemoteDescription(answer); err != nil {
		return err
	}

	fmt.Println("WebRTC Connection Established!")
	
	return nil
}

// SendFile sends a file to a peer over a WebRTC Data Channel
func (w *WebRTCManager) SendFile(peerID peer.ID, filePath string) error {
	w.pcMutex.RLock()
	pc, ok := w.peerConnections[peerID]
	w.pcMutex.RUnlock()

	if !ok || pc == nil {
		return fmt.Errorf("no peer connection found for %s", peerID)
	}

	// Create Data Channel
	// Ordered=true is critical for file transfer
	ordered := true
	dc, err := pc.CreateDataChannel("file-transfer", &webrtc.DataChannelInit{
		Ordered: &ordered,
	})
	if err != nil {
		return err
	}

	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	stat, _ := file.Stat()
	fileSize := stat.Size()
	fileName := filepath.Base(filePath)

	// Calculate Hash (Integrity Check)
	fmt.Printf("Calculating hash for %s...\n", fileName)
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	fileHash := hex.EncodeToString(hash.Sum(nil))
	
	// Reset file pointer
	file.Seek(0, 0)

	dc.OnOpen(func() {
		fmt.Printf("Data channel opened. Sending file: %s (%d bytes). Hash: %s\n", fileName, fileSize, fileHash)

		// 1. Send Metadata (JSON)
		metadata := map[string]interface{}{
			"name": fileName,
			"size": fileSize,
			"hash": fileHash,
		}
		metaBytes, _ := json.Marshal(metadata)
		dc.Send(metaBytes)

		// 2. Send File Chunks
		buf := make([]byte, ChunkSize)
		totalSent := int64(0)
		for {
			n, err := file.Read(buf)
			if err != nil {
				if err == io.EOF {
					break
				}
				log.Printf("Error reading file: %v", err)
				return
			}
			
			if err := dc.Send(buf[:n]); err != nil {
				log.Printf("Error sending chunk: %v", err)
				return
			}
			
			totalSent += int64(n)
			// Simple progress log (throttle in real app)
			if totalSent% (1024*1024) == 0 { // Every 1MB
				fmt.Printf("Sent %d / %d bytes\n", totalSent, fileSize)
			}
		}
		fmt.Println("File sent successfully!")
		dc.Close()
		file.Close()
	})

	return nil
}

// handleDataChannel handles incoming file transfers
func (w *WebRTCManager) handleDataChannel(d *webrtc.DataChannel) {
	if d.Label() != "file-transfer" {
		return
	}

	var file *os.File
	var fileSize int64
	var receivedBytes int64
	var fileName string
	var expectedHash string
	var fileHasher = sha256.New()

	d.OnMessage(func(msg webrtc.DataChannelMessage) {
		// First message is metadata (check if file is nil)
		if file == nil {
			var metadata map[string]interface{}
			if err := json.Unmarshal(msg.Data, &metadata); err == nil {
				// Initialize file
				fileName = metadata["name"].(string)
				fileSize = int64(metadata["size"].(float64))
				if h, ok := metadata["hash"].(string); ok {
					expectedHash = h
				}

				// Ensure downloads dir exists
				_ = os.Mkdir("downloads", 0755)
				outPath := filepath.Join("downloads", fileName)
				
				var err error
				file, err = os.Create(outPath)
				if err != nil {
					log.Printf("Failed to create file: %v", err)
					d.Close()
					return
				}
				fmt.Printf("Receiving file: %s (%d bytes). Expecting hash: %s\n", fileName, fileSize, expectedHash)
				return
			}
		}

		// Subsequent messages are chunks
		if file != nil {
			n, err := file.Write(msg.Data)
			if err != nil {
				log.Printf("Error writing to file: %v", err)
				return
			}
			// Update hash
			fileHasher.Write(msg.Data)
			
			receivedBytes += int64(n)

			if receivedBytes >= fileSize {
				file.Close()
				fmt.Printf("File reception complete: %s\n", fileName)
				
				// Verify Hash
				finalHash := hex.EncodeToString(fileHasher.Sum(nil))
				if expectedHash != "" && finalHash != expectedHash {
					fmt.Printf("[CRITICAL] File Integrity Mismatch! Expected: %s, Got: %s\n", expectedHash, finalHash)
				} else {
					fmt.Printf("[SUCCESS] File Integrity Verified.\n")
				}
				
				d.Close()
			}
		}
	})
}

