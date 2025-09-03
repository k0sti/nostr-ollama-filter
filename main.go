package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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
	Debug        bool
	Verbose      bool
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
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Format string `json:"format"`
	Stream bool   `json:"stream"`
}

type OllamaResponse struct {
	Response string `json:"response"`
}

type MatchResponse struct {
	Match  bool   `json:"match"`
	Reason string `json:"reason"`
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
	rootCmd.Flags().String("model", getEnvOrDefault("NOF_OLLAMA_MODEL", "phi4-mini"), "LLM model to use")
	rootCmd.Flags().Bool("debug", getEnvOrDefault("NOF_DEBUG", "") == "true", "Enable debug logging")
	rootCmd.Flags().Bool("verbose", getEnvOrDefault("NOF_VERBOSE", "") == "true", "Print one line for unmatched messages")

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
	debug, _ := cmd.Flags().GetBool("debug")
	verbose, _ := cmd.Flags().GetBool("verbose")
	config := Config{
		Query:        cmd.Flag("query").Value.String(),
		MaxProcessed: getIntFlag(cmd, "max-processed"),
		MaxMatched:   getIntFlag(cmd, "max-matched"),
		RelayURL:     cmd.Flag("relay").Value.String(),
		OllamaURL:    cmd.Flag("ollama").Value.String(),
		Model:        cmd.Flag("model").Value.String(),
		Debug:        debug,
		Verbose:      verbose,
	}

	if err := filterMessages(config); err != nil {
		log.Fatal(err)
	}
}

func getIntFlag(cmd *cobra.Command, name string) int {
	value, _ := cmd.Flags().GetInt(name)
	return value
}

func debugLog(config Config, format string, args ...interface{}) {
	if config.Debug {
		log.Printf("[DEBUG] "+format, args...)
	}
}

func filterMessages(config Config) error {
	debugLog(config, "Connecting to relay: %s", config.RelayURL)
	conn, err := connectToRelay(config.RelayURL)
	if err != nil {
		return fmt.Errorf("failed to connect to relay: %w", err)
	}
	defer conn.Close()
	debugLog(config, "Connected to relay successfully")

	debugLog(config, "Subscribing to events (kind:1)")
	if err := subscribeToEvents(conn); err != nil {
		return fmt.Errorf("failed to subscribe: %w", err)
	}
	debugLog(config, "Subscription sent successfully")

	processed := 0
	matched := 0

	debugLog(config, "Starting message processing loop (max_processed=%d, max_matched=%d)", config.MaxProcessed, config.MaxMatched)
	for processed < config.MaxProcessed && matched < config.MaxMatched {
		debugLog(config, "Reading message from relay...")
		msg, err := readNostrMessage(conn)
		if err != nil {
			log.Printf("Error reading message: %v", err)
			continue
		}

		debugLog(config, "Received message type: %s", msg.Type)
		if msg.Event == nil || msg.Event.Kind != 1 {
			debugLog(config, "Skipping non-text event (kind=%v)", func() interface{} {
				if msg.Event != nil {
					return msg.Event.Kind
				}
				return "nil"
			}())
			continue
		}

		processed++
		debugLog(config, "Processing message %d: %.50s...", processed, msg.Event.Content)

		debugLog(config, "Checking message with Ollama...")
		isMatch, reason, err := checkWithOllama(config, msg.Event.Content)
		if err != nil {
			log.Printf("Error checking with Ollama: %v", err)
			continue
		}

		debugLog(config, "Ollama result: match=%v, reason=%s", isMatch, reason)
		if isMatch {
			printMatchedMessage(msg.Event, reason)
			matched++
			debugLog(config, "Match found! Total matches: %d", matched)
		} else if config.Verbose {
			printUnmatchedMessage(msg.Event, reason)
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

func checkWithOllama(config Config, content string) (bool, string, error) {
	debugLog(config, "Making request to Ollama: %s (model: %s)", config.OllamaURL, config.Model)
	client := &http.Client{Timeout: 30 * time.Second}

	prompt := fmt.Sprintf("You are a content filter. Does the following message match this query? Respond with JSON containing a boolean 'match' field and a 'reason' field explaining why it matches or doesn't match.\n\nQuery: %s\n\nMessage: %s\n\nExample response: {\"match\": true, \"reason\": \"Message discusses programming languages and coding practices\"}\n\nResponse (JSON only):", config.Query, content)

	reqBody := OllamaRequest{
		Model:  config.Model,
		Prompt: prompt,
		Format: "json",
		Stream: false,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return false, "", err
	}

	resp, err := client.Post(config.OllamaURL+"/api/generate", "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return false, "", err
	}
	defer resp.Body.Close()
	debugLog(config, "Ollama API response status: %s", resp.Status)

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return false, "", fmt.Errorf("Ollama API error %d: %s", resp.StatusCode, string(body))
	}

	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return false, "", err
	}

	debugLog(config, "Ollama raw response: %s", ollamaResp.Response)

	var matchResp MatchResponse
	if err := json.Unmarshal([]byte(ollamaResp.Response), &matchResp); err != nil {
		debugLog(config, "Failed to parse match response: %v", err)
		return false, "", err
	}

	return matchResp.Match, matchResp.Reason, nil
}

func pubkeyToNpub(pubkey string) string {
	if len(pubkey) != 64 {
		return pubkey
	}
	
	data, err := hex.DecodeString(pubkey)
	if err != nil {
		return pubkey
	}
	
	hash := sha256.Sum256(append([]byte{0x01}, data...))
	checksum := hash[:4]
	
	fullData := append([]byte{0x01}, data...)
	fullData = append(fullData, checksum...)
	
	return bech32Encode("npub", fullData)
}

func bech32Encode(hrp string, data []byte) string {
	return hrp + "1" + hex.EncodeToString(data)
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func printMatchedMessage(event *NostrEvent, reason string) {
	timestamp := time.Unix(event.CreatedAt, 0).Format("2006-01-02 15:04:05")
	npub := pubkeyToNpub(event.PubKey)
	
	fmt.Printf("\n--- Match Found ---\n")
	fmt.Printf("Time: %s\n", timestamp)
	fmt.Printf("Author: %s\n", npub)
	fmt.Printf("Event ID: %s\n", event.ID)
	fmt.Printf("Reason: %s\n", reason)
	fmt.Printf("Content:\n%s\n", event.Content)
	fmt.Printf("--- End ---\n\n")
}

func printUnmatchedMessage(event *NostrEvent, reason string) {
	truncatedContent := truncateString(event.Content, 60)
	fmt.Printf("- [%s] %s\n", truncatedContent, reason)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		log.Fatal(err)
	}
}