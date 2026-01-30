package p2p

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/peer"
)

type ChatMessage struct {
	SenderID  string    `json:"sender_id"`
	RoomName  string    `json:"room_name"`
	Content   string    `json:"content"`
	Timestamp time.Time `json:"timestamp"`
}

type ChatManager struct {
	ps           *pubsub.PubSub
	topics       map[string]*pubsub.Topic
	subscriptions map[string]*pubsub.Subscription
	messages     []ChatMessage
	msgMutex     sync.RWMutex
	selfID       peer.ID
}

func NewChatManager(ctx context.Context, ps *pubsub.PubSub, selfID peer.ID) *ChatManager {
	return &ChatManager{
		ps:            ps,
		topics:        make(map[string]*pubsub.Topic),
		subscriptions: make(map[string]*pubsub.Subscription),
		messages:      make([]ChatMessage, 0),
		selfID:        selfID,
	}
}

// JoinChatRoom subscribes to a chat room topic
func (cm *ChatManager) JoinChatRoom(roomName string) error {
	topicName := "filechat:room:" + roomName
	
	// Check if already joined
	if _, ok := cm.topics[roomName]; ok {
		return nil
	}

	// Join Topic
	t, err := cm.ps.Join(topicName)
	if err != nil {
		return err
	}

	// Subscribe
	sub, err := t.Subscribe()
	if err != nil {
		return err
	}

	cm.topics[roomName] = t
	cm.subscriptions[roomName] = sub

	// Start listening loop
	go cm.listenLoop(sub, roomName)

	return nil
}

// SendMessage publishes a message to the room
func (cm *ChatManager) SendMessage(ctx context.Context, roomName, content string) error {
	t, ok := cm.topics[roomName]
	if !ok {
		return fmt.Errorf("not joined room %s", roomName)
	}

	msg := ChatMessage{
		SenderID:  cm.selfID.String(),
		RoomName:  roomName,
		Content:   content,
		Timestamp: time.Now(),
	}

	msgBytes, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	return t.Publish(ctx, msgBytes)
}

// GetMessages returns recent messages
func (cm *ChatManager) GetMessages() []ChatMessage {
	cm.msgMutex.RLock()
	defer cm.msgMutex.RUnlock()
	// Return copy
	msgs := make([]ChatMessage, len(cm.messages))
	copy(msgs, cm.messages)
	return msgs
}

func (cm *ChatManager) listenLoop(sub *pubsub.Subscription, roomName string) {
	ctx := context.Background()
	for {
		m, err := sub.Next(ctx)
		if err != nil {
			fmt.Printf("Subscription closed for %s: %v\n", roomName, err)
			return
		}

		// Self-messages are delivered by GossipSub too, but we can verify sender matches
		if m.ReceivedFrom == cm.selfID {
			// We might process it or ignore it depending on UX. 
			// Let's process it so we receive our own messages via the loop for consistency.
		}

		var chatMsg ChatMessage
		if err := json.Unmarshal(m.Data, &chatMsg); err != nil {
			continue
		}

		cm.msgMutex.Lock()
		cm.messages = append(cm.messages, chatMsg)
		// Keep last 50 messages
		if len(cm.messages) > 50 {
			cm.messages = cm.messages[len(cm.messages)-50:]
		}
		cm.msgMutex.Unlock()
		
		fmt.Printf("[%s] %s: %s\n", chatMsg.RoomName, chatMsg.SenderID, chatMsg.Content)
	}
}
