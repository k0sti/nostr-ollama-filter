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
	"strings"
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
	Mode         string
	Threshold    int
	Debug        map[string]bool
	Cutoff       int
}

type NostrEvent struct {
	ID        string     `json:"id"`
	Kind      int        `json:"kind"`
	Content   string     `json:"content"`
	Tags      [][]string `json:"tags"`
	PubKey    string     `json:"pubkey"`
	CreatedAt int64      `json:"created_at"`
	Sig       string     `json:"sig"`
}

type NostrMessage struct {
	Type           string        `json:"-"`
	SubscriptionID string        `json:"-"`
	Event          *NostrEvent   `json:"-"`
	Raw            []interface{} `json:"-"`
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

type SimpleMatchResponse struct {
	Match  bool   `json:"match"`
	Reason string `json:"reason,omitempty"`
}

type RelevanceResponse struct {
	MatchPercentage int    `json:"match_percentage"`
	Match           bool   `json:"match"`
	PrimaryTopic    string `json:"primary_topic"`
	Reason          string `json:"reason,omitempty"`
}

// Batch processing structures
type MessageBatch struct {
	Messages      []NostrEvent
	CollectedAt   time.Time
	ProcessedAt   time.Time
	BatchNumber   int
	TotalMessages int
}

type BatchMatchResult struct {
	Index     int    `json:"index"`
	Matches   bool   `json:"matches"`
	Reasoning string `json:"reasoning"`
}

type BatchScoreResult struct {
	Index     int    `json:"index"`
	Score     int    `json:"score"`
	Reasoning string `json:"reasoning"`
}

type SimpleBatchResponse struct {
	Matches []BatchMatchResult `json:"matches"`
	Summary string             `json:"summary,omitempty"`
}

type RelevanceBatchResponse struct {
	Scores  []BatchScoreResult `json:"scores"`
	Summary string             `json:"summary,omitempty"`
}

var rootCmd = &cobra.Command{
	Use:   "nof [flags]",
	Short: "Filter Nostr messages using Ollama LLM",
	Long: `Nostr-Ollama Filter (NOF) connects to Nostr relays and filters messages using local AI.

Examples:
  # Basic filtering for Bitcoin messages
  nof --query "bitcoin" --relay wss://relay.damus.io

  # Relevance mode with threshold
  nof --mode relevance --threshold 70 --query "programming"

  # Batch processing for efficiency
  nof --batch --batch-size 20 --query "security"

  # Debug mode to see prompts and processing
  nof --debug prompt,processing --query "nostr protocol"

Environment variables can be used instead of flags (e.g., NOF_QUERY, NOF_RELAY_URL).`,
	Run: runFilter,
}

func init() {
	godotenv.Load()

	// Flags
	rootCmd.Flags().String("query", getEnvOrDefault("NOF_QUERY", "message is about bitcoin"), "Natural-language query for filtering")
	rootCmd.Flags().Int("max-processed", getEnvOrDefaultInt("NOF_MAX_PROCESSED", 1000), "Maximum number of processed messages")
	rootCmd.Flags().Int("max-matched", getEnvOrDefaultInt("NOF_MAX_MATCHED", 10), "Maximum number of matched messages")
	rootCmd.Flags().String("relay", getEnvOrDefault("NOF_RELAY_URL", "wss://relay.nostr.band"), "Nostr relay URL")
	rootCmd.Flags().String("ollama-url", getEnvOrDefault("NOF_OLLAMA_URL", "http://localhost:11434"), "Ollama API endpoint")
	rootCmd.Flags().String("model", getEnvOrDefault("NOF_OLLAMA_MODEL", "qwen3:0.6b"), "LLM model to use")
	rootCmd.Flags().String("mode", getEnvOrDefault("NOF_MODE", "relevance"), `Filtering mode:
  simple    - Binary match/no-match classification
  relevance - Score messages 0-100 with threshold filtering`)
	rootCmd.Flags().Int("threshold", getEnvOrDefaultInt("NOF_THRESHOLD", 60), "Minimum relevance score to display (relevance mode only)")
	rootCmd.Flags().String("debug", getEnvOrDefault("NOF_DEBUG", ""), `Enable debug output for specific categories (comma-separated):
  all        - Enable all debug categories
  prompt     - Show LLM prompts sent to Ollama
  ollama     - Show Ollama API requests and responses
  relay      - Show Nostr relay connection and subscription details
  processing - Show message processing progress and statistics
  nomatch    - Show non-matching messages with scores/reasons
Example: --debug prompt,ollama`)
	rootCmd.Flags().Int("cutoff", getEnvOrDefaultInt("NOF_CUTOFF", 200), "Maximum characters for message content (0 = no cutoff)")
	
	// Batch mode flags
	rootCmd.Flags().Bool("batch", false, "Enable batch processing mode")
	rootCmd.Flags().Int("batch-size", getEnvOrDefaultInt("NOF_BATCH_SIZE", 20), "Number of messages per batch (batch mode only)")
	rootCmd.Flags().Duration("ollama-timeout", 60*time.Second, "Timeout for Ollama API calls")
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
	debugStr, _ := cmd.Flags().GetString("debug")
	debugCategories := parseDebugCategories(debugStr)
	mode, _ := cmd.Flags().GetString("mode")
	threshold, _ := cmd.Flags().GetInt("threshold")
	batchMode, _ := cmd.Flags().GetBool("batch")

	if mode != "simple" && mode != "relevance" {
		log.Fatal("Invalid mode. Must be 'simple' or 'relevance'")
	}

	config := Config{
		Query:        cmd.Flag("query").Value.String(),
		MaxProcessed: getIntFlag(cmd, "max-processed"),
		MaxMatched:   getIntFlag(cmd, "max-matched"),
		RelayURL:     cmd.Flag("relay").Value.String(),
		OllamaURL:    cmd.Flag("ollama-url").Value.String(),
		Model:        cmd.Flag("model").Value.String(),
		Mode:         mode,
		Threshold:    threshold,
		Debug:        debugCategories,
		Cutoff:       getIntFlag(cmd, "cutoff"),
	}

	if batchMode {
		batchSize, _ := cmd.Flags().GetInt("batch-size")
		ollamaTimeout, _ := cmd.Flags().GetDuration("ollama-timeout")
		if err := filterBatchMessages(config, batchSize, ollamaTimeout); err != nil {
			log.Fatal(err)
		}
	} else {
		if err := filterMessages(config); err != nil {
			log.Fatal(err)
		}
	}
}

func getIntFlag(cmd *cobra.Command, name string) int {
	value, _ := cmd.Flags().GetInt(name)
	return value
}

func parseDebugCategories(debugStr string) map[string]bool {
	categories := make(map[string]bool)
	if debugStr == "" {
		return categories
	}
	
	parts := strings.Split(debugStr, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "all" || part == "true" {
			categories["prompt"] = true
			categories["ollama"] = true
			categories["relay"] = true
			categories["processing"] = true
			categories["nomatch"] = true
		} else if part != "" {
			categories[part] = true
		}
	}
	return categories
}

func debugLog(config Config, category string, format string, args ...interface{}) {
	if config.Debug[category] {
		log.Printf("[DEBUG:%s] "+format, append([]interface{}{strings.ToUpper(category)}, args...)...)
	}
}

func prettyJSON(data interface{}) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(data); err != nil {
		// Fall back to regular marshaling if pretty-print fails
		if jsonBytes, err := json.Marshal(data); err == nil {
			return string(jsonBytes)
		}
		return fmt.Sprintf("%v", data)
	}
	// Remove trailing newline that Encode adds
	result := buf.String()
	if len(result) > 0 && result[len(result)-1] == '\n' {
		result = result[:len(result)-1]
	}
	return result
}

func filterMessages(config Config) error {
	debugLog(config, "relay", "Connecting to relay: %s", config.RelayURL)
	conn, err := connectToRelay(config.RelayURL)
	if err != nil {
		return fmt.Errorf("failed to connect to relay: %w", err)
	}
	defer conn.Close()
	debugLog(config, "relay", "Connected to relay successfully")

	debugLog(config, "relay", "Subscribing to events (kind:1)")
	if err := subscribeToEvents(conn, config); err != nil {
		return fmt.Errorf("failed to subscribe: %w", err)
	}
	debugLog(config, "relay", "Subscription sent successfully")

	processed := 0
	matched := 0

	debugLog(config, "processing", "Starting message processing loop (max_processed=%d, max_matched=%d)", config.MaxProcessed, config.MaxMatched)
	for processed < config.MaxProcessed && matched < config.MaxMatched {
		debugLog(config, "relay", "Reading message from relay...")
		msg, err := readNostrMessage(conn, config)
		if err != nil {
			return fmt.Errorf("error reading message from relay: %w", err)
		}

		debugLog(config, "relay", "Received message type: %s", msg.Type)
		if msg.Event == nil || msg.Event.Kind != 1 {
			debugLog(config, "processing", "Skipping non-text event (kind=%v)", func() interface{} {
				if msg.Event != nil {
					return msg.Event.Kind
				}
				return "nil"
			}())
			continue
		}

		processed++
		
		// Apply cutoff to message content if configured
		messageContent := msg.Event.Content
		if config.Cutoff > 0 && len(messageContent) > config.Cutoff {
			debugLog(config, "processing", "Truncating message from %d to %d characters", len(messageContent), config.Cutoff)
			messageContent = messageContent[:config.Cutoff]
		}
		
		debugLog(config, "processing", "Processing message %d: %.50s...", processed, messageContent)

		debugLog(config, "ollama", "Checking message with Ollama...")
		response, err := checkWithOllama(config, messageContent)
		if err != nil {
			return fmt.Errorf("error checking with Ollama: %w", err)
		}

		shouldDisplay := shouldDisplayMessage(config, response)
		debugLog(config, "ollama", "Result: display=%v", shouldDisplay)

		if shouldDisplay {
			matched++
			var score int = -1
			var reason string
			switch r := response.(type) {
			case SimpleMatchResponse:
				reason = r.Reason
			case RelevanceResponse:
				score = r.MatchPercentage
				reason = r.Reason
			}
			printMessage(msg.Event, processed, matched, score, reason)
			debugLog(config, "processing", "Match found! Total matches: %d", matched)
		} else if config.Debug["nomatch"] {
			// Show non-matches with standard header format
			var score int = -1
			var reason string
			switch r := response.(type) {
			case SimpleMatchResponse:
				reason = r.Reason
			case RelevanceResponse:
				score = r.MatchPercentage
				reason = r.Reason
			}
			// Use 0 for matched count since it's not a match
			printMessage(msg.Event, processed, 0, score, reason)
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

func subscribeToEvents(conn *websocket.Conn, config Config) error {
	subscription := []interface{}{
		"REQ",
		"sub1",
		map[string]interface{}{
			"kinds": []int{1},
		},
	}

	debugLog(config, "relay", "Subscription message:\n%s", prettyJSON(subscription))
	return conn.WriteJSON(subscription)
}

func readNostrMessage(conn *websocket.Conn, config Config) (*NostrMessage, error) {
	var raw []interface{}
	if err := conn.ReadJSON(&raw); err != nil {
		return nil, err
	}

	debugLog(config, "relay", "Raw message received:\n%s", prettyJSON(raw))
	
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

func buildSimplePrompt(query, content string) string {
	return fmt.Sprintf(`Respond ONLY with valid JSON. Do not include any text before or after the JSON.

Task: Determine if a message passes a filter.

Filter: %s

Required JSON structure:
{"match": true} or {"match": false}

Input message to analyze:
%s`, query, content)
}

func buildRelevancePrompt(query, content string) string {
	return fmt.Sprintf(`Respond ONLY with valid JSON. Do not include any text before or after the JSON.

Task: Determine if a message passes a filter.

Filter: %s

Required JSON structure:
{
  "match_percentage": [number 0-100],
  "match": [true or false],
  "reason": "[one sentence]"
}

Input message to analyze:
%s`, query, content)
}

func checkWithOllama(config Config, content string) (interface{}, error) {
	ollamaEndpoint := strings.TrimRight(config.OllamaURL, "/") + "/api/generate"
	debugLog(config, "ollama", "Making request to Ollama: %s (model: %s)", ollamaEndpoint, config.Model)
	client := &http.Client{Timeout: 30 * time.Second}

	var prompt string
	if config.Mode == "simple" {
		prompt = buildSimplePrompt(config.Query, content)
	} else {
		prompt = buildRelevancePrompt(config.Query, content)
	}
	
	debugLog(config, "prompt", "Prompt:\n%s", prompt)

	reqBody := OllamaRequest{
		Model:  config.Model,
		Prompt: prompt,
		Format: "json",
		Stream: false,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	
	debugLog(config, "ollama", "Request JSON:\n%s", prettyJSON(reqBody))

	resp, err := client.Post(ollamaEndpoint, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	debugLog(config, "ollama", "API response status: %s", resp.Status)

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama API error %d: %s", resp.StatusCode, string(body))
	}

	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return nil, err
	}

	debugLog(config, "ollama", "Raw response:\n%s", ollamaResp.Response)

	if config.Mode == "simple" {
		var matchResp SimpleMatchResponse
		if err := json.Unmarshal([]byte(ollamaResp.Response), &matchResp); err != nil {
			debugLog(config, "ollama", "Failed to parse simple response: %v", err)
			return nil, err
		}
		return matchResp, nil
	} else {
		var relevanceResp RelevanceResponse
		if err := json.Unmarshal([]byte(ollamaResp.Response), &relevanceResp); err != nil {
			debugLog(config, "ollama", "Failed to parse relevance response: %v", err)
			return nil, err
		}
		return relevanceResp, nil
	}
}

func shouldDisplayMessage(config Config, response interface{}) bool {
	switch r := response.(type) {
	case SimpleMatchResponse:
		return r.Match
	case RelevanceResponse:
		return r.MatchPercentage >= config.Threshold
	default:
		return false
	}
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

func printMessage(event *NostrEvent, processedNum int, matchedNum int, score int, reason string) {
	printMessageWithBatch(event, processedNum, matchedNum, score, reason, 0, 0)
}

func printMessageWithBatch(event *NostrEvent, processedNum int, matchedNum int, score int, reason string, batchNum int, batchIdx int) {
	// Format timestamp
	timestamp := time.Unix(event.CreatedAt, 0).Format("15:04:05")
	
	// Format npub (12 chars)
	npub := pubkeyToNpub(event.PubKey)
	if len(npub) > 12 {
		npub = npub[:12]
	}
	
	// Format event ID (8 chars)
	eventID := event.ID
	if len(eventID) > 8 {
		eventID = eventID[:8]
	}
	
	// Build header line with fixed-size fields
	var header string
	if batchNum > 0 {
		// Batch mode: include batch number and index
		if score >= 0 {
			// Relevance mode with score
			header = fmt.Sprintf("-- B%02d/%02d #%04d/#%03d [%3d] %s %-12s event:%s",
				batchNum, batchIdx, processedNum, matchedNum, score, timestamp, npub, eventID)
		} else {
			// Simple mode without score
			header = fmt.Sprintf("-- B%02d/%02d #%04d/#%03d      %s %-12s event:%s",
				batchNum, batchIdx, processedNum, matchedNum, timestamp, npub, eventID)
		}
	} else {
		// Single message mode
		if score >= 0 {
			// Relevance mode with score
			header = fmt.Sprintf("-- #%04d/#%03d [%3d] %s %-12s event:%s",
				processedNum, matchedNum, score, timestamp, npub, eventID)
		} else {
			// Simple mode without score
			header = fmt.Sprintf("-- #%04d/#%03d      %s %-12s event:%s",
				processedNum, matchedNum, timestamp, npub, eventID)
		}
	}
	
	fmt.Println(header)
	
	// Print reason if available
	if reason != "" {
		fmt.Printf("REASON: %s\n", reason)
	}
	
	// Print content
	content := event.Content
	// Replace newlines with spaces for cleaner output
	content = strings.ReplaceAll(content, "\n", " ")
	if len(content) > 200 {
		content = content[:197] + "..."
	}
	fmt.Printf("%s\n", content)
	fmt.Println()
}



func filterBatchMessages(config Config, batchSize int, ollamaTimeout time.Duration) error {
	debugLog(config, "relay", "Connecting to relay: %s", config.RelayURL)
	conn, err := connectToRelay(config.RelayURL)
	if err != nil {
		return fmt.Errorf("failed to connect to relay: %w", err)
	}
	defer conn.Close()

	debugLog(config, "relay", "Subscribing to events (kind:1)")
	if err := subscribeToEvents(conn, config); err != nil {
		return fmt.Errorf("failed to subscribe: %w", err)
	}

	batchNumber := 0
	totalProcessed := 0
	totalMatched := 0

	for totalProcessed < config.MaxProcessed && totalMatched < config.MaxMatched {
		// Calculate how many messages we can still process
		remainingToProcess := config.MaxProcessed - totalProcessed
		currentBatchSize := min(batchSize, remainingToProcess)

		batch, err := collectBatch(conn, config, currentBatchSize, 30*time.Second)
		if err != nil {
			return fmt.Errorf("error collecting batch: %w", err)
		}

		if len(batch.Messages) == 0 {
			debugLog(config, "processing", "Empty batch, continuing...")
			continue
		}

		batchNumber++
		batch.BatchNumber = batchNumber
		batchProcessedBase := totalProcessed
		totalProcessed += len(batch.Messages)

		matches, err := processBatchWithTimeout(config, batch, ollamaTimeout)
		if err != nil {
			return fmt.Errorf("error processing batch: %w", err)
		}

		// Display matches up to max-matched limit
		for _, match := range matches {
			if totalMatched >= config.MaxMatched {
				break
			}
			
			if match.Index >= len(batch.Messages) {
				continue
			}
			
			event := &batch.Messages[match.Index]
			processedNum := batchProcessedBase + match.Index + 1
			matchedNum := totalMatched + 1
			
			printMessageWithBatch(event, processedNum, matchedNum, match.Score, match.Reasoning, 
				batch.BatchNumber, match.Index + 1)
			
			totalMatched++
		}

		if totalMatched >= config.MaxMatched {
			break
		}
	}

	// Print final statistics
	if totalProcessed > 0 {
		percentage := float64(totalMatched) / float64(totalProcessed) * 100
		fmt.Fprintf(os.Stderr, "\nBatches: %d, Messages: %d, Matches: %d (%.1f%%)\n", 
			batchNumber, totalProcessed, totalMatched, percentage)
	}

	return nil
}

func collectBatch(conn *websocket.Conn, config Config, batchSize int, timeout time.Duration) (*MessageBatch, error) {
	batch := &MessageBatch{
		Messages:    make([]NostrEvent, 0, batchSize),
		CollectedAt: time.Now(),
	}

	deadline := time.After(timeout)
	
	for len(batch.Messages) < batchSize {
		msgChan := make(chan *NostrMessage, 1)
		errChan := make(chan error, 1)
		
		go func() {
			msg, err := readNostrMessage(conn, config)
			if err != nil {
				errChan <- err
				return
			}
			msgChan <- msg
		}()
		
		select {
		case <-deadline:
			debugLog(config, "processing", "Batch timeout reached with %d messages", len(batch.Messages))
			return batch, nil
		case err := <-errChan:
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				return nil, fmt.Errorf("websocket connection lost: %w", err)
			}
			// Log non-critical errors but continue
			debugLog(config, "relay", "Non-critical error reading message: %v", err)
			continue
		case msg := <-msgChan:
			if msg.Event != nil && msg.Event.Kind == 1 {
				batch.Messages = append(batch.Messages, *msg.Event)
				debugLog(config, "processing", "Collected message %d/%d", len(batch.Messages), batchSize)
			}
		}
	}

	return batch, nil
}

func buildBatchPrompt(config Config, batch *MessageBatch) string {
	var prompt strings.Builder

	prompt.WriteString("Respond ONLY with valid JSON. Do not include any text before or after the JSON.\n\n")
	
	if config.Mode == "simple" {
		prompt.WriteString(fmt.Sprintf("Task: Analyze %d Nostr messages for content matching.\n", len(batch.Messages)))
		prompt.WriteString(fmt.Sprintf("Filter: \"%s\"\n\n", config.Query))
		prompt.WriteString("For each message, determine if it matches the query.\n\n")
		
		prompt.WriteString("Required JSON structure:\n")
		prompt.WriteString("{\n")
		prompt.WriteString("  \"matches\": [\n")
		prompt.WriteString("    {\n")
		prompt.WriteString("      \"index\": <message_index>,\n")
		prompt.WriteString("      \"matches\": true/false,\n")
		prompt.WriteString("      \"reasoning\": \"<brief explanation>\"\n")
		prompt.WriteString("    }\n")
		prompt.WriteString("  ],\n")
		prompt.WriteString("  \"summary\": \"<optional batch-level insights>\"\n")
		prompt.WriteString("}\n\n")
		
		prompt.WriteString("Messages to analyze:\n")
		for i, msg := range batch.Messages {
			prompt.WriteString(fmt.Sprintf("---\nMessage %d:\n%s\n---\n", i, msg.Content))
		}
	} else {
		prompt.WriteString(fmt.Sprintf("Task: Score the match percentage (0-100) of %d Nostr messages.\n", len(batch.Messages)))
		prompt.WriteString(fmt.Sprintf("Filter: \"%s\"\n\n", config.Query))
		
		prompt.WriteString("Required JSON structure:\n")
		prompt.WriteString("{\n")
		prompt.WriteString("  \"scores\": [\n")
		prompt.WriteString("    {\n")
		prompt.WriteString("      \"index\": <message_index>,\n")
		prompt.WriteString("      \"score\": <0-100>,\n")
		prompt.WriteString("      \"reasoning\": \"<brief explanation>\"\n")
		prompt.WriteString("    }\n")
		prompt.WriteString("  ],\n")
		prompt.WriteString("  \"summary\": \"<optional batch-level insights>\"\n")
		prompt.WriteString("}\n\n")
		
		prompt.WriteString("Messages to analyze:\n")
		for i, msg := range batch.Messages {
			prompt.WriteString(fmt.Sprintf("---\nMessage %d:\n%s\n---\n", i, msg.Content))
		}
	}

	return prompt.String()
}

type BatchMatchInfo struct {
	Index     int
	Score     int
	Reasoning string
}

func processBatchWithTimeout(config Config, batch *MessageBatch, timeout time.Duration) ([]BatchMatchInfo, error) {
	batch.ProcessedAt = time.Now()
	
	prompt := buildBatchPrompt(config, batch)
	debugLog(config, "prompt", "Batch prompt:\n%s", prompt)

	ollamaEndpoint := strings.TrimRight(config.OllamaURL, "/") + "/api/generate"
	client := &http.Client{Timeout: timeout}

	reqBody := OllamaRequest{
		Model:  config.Model,
		Prompt: prompt,
		Format: "json",
		Stream: false,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	resp, err := client.Post(ollamaEndpoint, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama API error %d: %s", resp.StatusCode, string(body))
	}

	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return nil, err
	}

	debugLog(config, "ollama", "Batch response:\n%s", ollamaResp.Response)

	var matches []BatchMatchInfo
	
	if config.Mode == "simple" {
		var batchResp SimpleBatchResponse
		if err := json.Unmarshal([]byte(ollamaResp.Response), &batchResp); err != nil {
			return nil, fmt.Errorf("failed to parse batch response: %v", err)
		}
		
		for _, match := range batchResp.Matches {
			if match.Matches && match.Index < len(batch.Messages) {
				matches = append(matches, BatchMatchInfo{
					Index:     match.Index,
					Score:     -1,
					Reasoning: match.Reasoning,
				})
			}
		}
		
		if batchResp.Summary != "" {
			debugLog(config, "processing", "Batch Summary: %s", batchResp.Summary)
		}
	} else {
		var batchResp RelevanceBatchResponse
		if err := json.Unmarshal([]byte(ollamaResp.Response), &batchResp); err != nil {
			return nil, fmt.Errorf("failed to parse batch response: %v", err)
		}
		
		for _, score := range batchResp.Scores {
			if score.Score >= config.Threshold && score.Index < len(batch.Messages) {
				matches = append(matches, BatchMatchInfo{
					Index:     score.Index,
					Score:     score.Score,
					Reasoning: score.Reasoning,
				})
			}
		}
		
		if batchResp.Summary != "" {
			debugLog(config, "processing", "Batch Summary: %s", batchResp.Summary)
		}
	}

	return matches, nil
}


func main() {
	if err := rootCmd.Execute(); err != nil {
		log.Fatal(err)
	}
}
