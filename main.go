package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
)

type Config struct {
	Query        string
	MaxProcessed int
	MaxMatched   int
	RelayURL     string
	OllamaURL    string
	Model        string
}

type NostrEvent struct {
	ID      string   `json:"id"`
	Kind    int      `json:"kind"`
	Content string   `json:"content"`
	Tags    [][]string `json:"tags"`
	PubKey  string   `json:"pubkey"`
	CreatedAt int64  `json:"created_at"`
	Sig     string   `json:"sig"`
}

type NostrMessage struct {
	Type        string      `json:"-"`
	SubscriptionID string   `json:"-"`
	Event       *NostrEvent `json:"-"`
	Raw         []interface{} `json:"-"`
}

type OllamaRequest struct {
	Model    string    `json:"model"`
	Format   string    `json:"format"`
	Stream   bool      `json:"stream"`
	Messages []Message `json:"messages"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type OllamaResponse struct {
	Match bool `json:"match"`
}

var rootCmd = &cobra.Command{
	Use:   "nostr-ollama-filter",
	Short: "Filter Nostr messages using Ollama LLM",
	Run:   runFilter,
}

func init() {
	godotenv.Load()

	rootCmd.Flags().String("query", getEnvOrDefault("NOF_QUERY", ""), "Natural-language query for filtering (required)")
	rootCmd.Flags().Int("max-processed", getEnvOrDefaultInt("NOF_MAX_PROCESSED", 1000), "Maximum number of processed messages")
	rootCmd.Flags().Int("max-matched", getEnvOrDefaultInt("NOF_MAX_MATCHED", 10), "Maximum number of matched messages")
	rootCmd.Flags().String("relay", getEnvOrDefault("NOF_RELAY_URL", ""), "Nostr relay URL (required)")
	rootCmd.Flags().String("ollama", getEnvOrDefault("NOF_OLLAMA_URL", "http://localhost:11434"), "Ollama API endpoint")
	rootCmd.Flags().String("model", getEnvOrDefault("NOF_OLLAMA_MODEL", "phi"), "LLM model to use")

	rootCmd.MarkFlagRequired("query")
	rootCmd.MarkFlagRequired("relay")
}

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvOrDefaultInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intValue, err := strconv.Atoi(value); err == nil {
			return intValue
		}
	}
	return defaultValue
}

func runFilter(cmd *cobra.Command, args []string) {
	config := Config{
		Query:        cmd.Flag("query").Value.String(),
		MaxProcessed: getIntFlag(cmd, "max-processed"),
		MaxMatched:   getIntFlag(cmd, "max-matched"),
		RelayURL:     cmd.Flag("relay").Value.String(),
		OllamaURL:    cmd.Flag("ollama").Value.String(),
		Model:        cmd.Flag("model").Value.String(),
	}

	if err := filterMessages(config); err != nil {
		log.Fatal(err)
	}
}

func getIntFlag(cmd *cobra.Command, name string) int {
	value, _ := cmd.Flags().GetInt(name)
	return value
}

func filterMessages(config Config) error {
	conn, err := connectToRelay(config.RelayURL)
	if err != nil {
		return fmt.Errorf("failed to connect to relay: %w", err)
	}
	defer conn.Close()

	if err := subscribeToEvents(conn); err != nil {
		return fmt.Errorf("failed to subscribe: %w", err)
	}

	processed := 0
	matched := 0

	for processed < config.MaxProcessed && matched < config.MaxMatched {
		msg, err := readNostrMessage(conn)
		if err != nil {
			log.Printf("Error reading message: %v", err)
			continue
		}

		if msg.Event == nil || msg.Event.Kind != 1 {
			continue
		}

		processed++

		isMatch, err := checkWithOllama(config, msg.Event.Content)
		if err != nil {
			log.Printf("Error checking with Ollama: %v", err)
			continue
		}

		if isMatch {
			fmt.Println(msg.Event.Content)
			matched++
		}
	}

	percentage := float64(matched) / float64(processed) * 100
	fmt.Fprintf(os.Stderr, "\nMatched %d/%d messages (%.1f%%)\n", matched, processed, percentage)

	return nil
}

func connectToRelay(relayURL string) (*websocket.Conn, error) {
	u, err := url.Parse(relayURL)
	if err != nil {
		return nil, err
	}

	conn, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
	return conn, err
}

func subscribeToEvents(conn *websocket.Conn) error {
	subscription := []interface{}{
		"REQ",
		"sub1",
		map[string]interface{}{
			"kinds": []int{1},
		},
	}

	return conn.WriteJSON(subscription)
}

func readNostrMessage(conn *websocket.Conn) (*NostrMessage, error) {
	var raw []interface{}
	if err := conn.ReadJSON(&raw); err != nil {
		return nil, err
	}

	if len(raw) < 2 {
		return &NostrMessage{Raw: raw}, nil
	}

	msgType, ok := raw[0].(string)
	if !ok {
		return &NostrMessage{Raw: raw}, nil
	}

	if msgType == "EVENT" && len(raw) >= 3 {
		eventData, err := json.Marshal(raw[2])
		if err != nil {
			return nil, err
		}

		var event NostrEvent
		if err := json.Unmarshal(eventData, &event); err != nil {
			return nil, err
		}

		return &NostrMessage{
			Type:           msgType,
			SubscriptionID: raw[1].(string),
			Event:          &event,
			Raw:            raw,
		}, nil
	}

	return &NostrMessage{Type: msgType, Raw: raw}, nil
}

func checkWithOllama(config Config, content string) (bool, error) {
	client := &http.Client{Timeout: 30 * time.Second}

	reqBody := OllamaRequest{
		Model:  config.Model,
		Format: "json",
		Stream: false,
		Messages: []Message{
			{
				Role:    "system",
				Content: "You are a content filter. Does the user's message match the user's query message? Respond in JSON with a single boolean field named 'match'. Example: {\"match\": true}",
			},
			{
				Role:    "user",
				Content: fmt.Sprintf("Query: %s\n\nMessage: %s", config.Query, content),
			},
		},
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return false, err
	}

	resp, err := client.Post(config.OllamaURL+"/api/chat", "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return false, err
	}

	return ollamaResp.Match, nil
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		log.Fatal(err)
	}
}