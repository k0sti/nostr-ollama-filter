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
	RelevanceScore int    `json:"relevance_score"`
	Match          bool   `json:"match"`
	PrimaryTopic   string `json:"primary_topic"`
	Reason         string `json:"reason,omitempty"`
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
	Use:   "nof",
	Short: "Filter Nostr messages using Ollama LLM",
}

var queryCmd = &cobra.Command{
	Use:   "query [OPTIONS]",
	Short: "Filter Nostr messages in real-time",
	Run:   runFilter,
}

var promptCmd = &cobra.Command{
	Use:   "prompt [OPTIONS]",
	Short: "Display the LLM prompt without executing",
	Run:   runPrompt,
}

var batchCmd = &cobra.Command{
	Use:   "batch [OPTIONS]",
	Short: "Process Nostr messages in batches",
	Run:   runBatch,
}

func init() {
	godotenv.Load()

	// Add subcommands
	rootCmd.AddCommand(queryCmd)
	rootCmd.AddCommand(promptCmd)
	rootCmd.AddCommand(batchCmd)

	// Flags for query command
	queryCmd.Flags().String("query", getEnvOrDefault("NOF_QUERY", "message is about bitcoin"), "Natural-language query for filtering")
	queryCmd.Flags().Int("max-processed", getEnvOrDefaultInt("NOF_MAX_PROCESSED", 1000), "Maximum number of processed messages")
	queryCmd.Flags().Int("max-matched", getEnvOrDefaultInt("NOF_MAX_MATCHED", 10), "Maximum number of matched messages")
	queryCmd.Flags().String("relay", getEnvOrDefault("NOF_RELAY_URL", "wss://relay.nostr.band"), "Nostr relay URL")
	queryCmd.Flags().String("ollama-url", getEnvOrDefault("NOF_OLLAMA_URL", "http://localhost:11434"), "Ollama API endpoint")
	queryCmd.Flags().String("model", getEnvOrDefault("NOF_OLLAMA_MODEL", "qwen3:0.6b"), "LLM model to use")
	queryCmd.Flags().String("mode", getEnvOrDefault("NOF_MODE", "simple"), "Filtering mode (simple/relevance)")
	queryCmd.Flags().Int("threshold", getEnvOrDefaultInt("NOF_THRESHOLD", 60), "Minimum relevance score to display (relevance mode only)")
	queryCmd.Flags().String("debug", getEnvOrDefault("NOF_DEBUG", ""), "Enable debug categories (comma-separated: all,prompt,ollama,relay,processing,nomatch)")
	queryCmd.Flags().Int("cutoff", getEnvOrDefaultInt("NOF_CUTOFF", 200), "Maximum characters for message content (0 = no cutoff)")

	// Flags for prompt command
	promptCmd.Flags().String("query", getEnvOrDefault("NOF_QUERY", "message is about bitcoin"), "Natural-language query for filtering")
	promptCmd.Flags().String("mode", getEnvOrDefault("NOF_MODE", "simple"), "Filtering mode (simple/relevance)")
	promptCmd.Flags().String("content", "", "Sample message content to use in prompt (optional)")

	// Flags for batch command
	batchCmd.Flags().Int("batch-size", getEnvOrDefaultInt("NOF_BATCH_SIZE", 20), "Number of messages to collect before processing")
	batchCmd.Flags().Duration("batch-timeout", 30*time.Second, "Maximum time to wait for batch to fill")
	batchCmd.Flags().String("query", getEnvOrDefault("NOF_QUERY", "message is about bitcoin"), "Natural-language query for filtering")
	batchCmd.Flags().String("relay", getEnvOrDefault("NOF_RELAY_URL", "wss://relay.nostr.band"), "Nostr relay URL")
	batchCmd.Flags().String("ollama-url", getEnvOrDefault("NOF_OLLAMA_URL", "http://localhost:11434"), "Ollama API endpoint")
	batchCmd.Flags().String("model", getEnvOrDefault("NOF_OLLAMA_MODEL", "qwen3:0.6b"), "LLM model to use")
	batchCmd.Flags().String("mode", getEnvOrDefault("NOF_MODE", "simple"), "Filtering mode (simple/relevance)")
	batchCmd.Flags().Int("threshold", getEnvOrDefaultInt("NOF_THRESHOLD", 70), "Minimum relevance score to display (relevance mode only)")
	batchCmd.Flags().Int("max-batches", getEnvOrDefaultInt("NOF_MAX_BATCHES", 0), "Maximum batches to process (0=unlimited)")
	batchCmd.Flags().Bool("verbose", false, "Show all processed batches")
	batchCmd.Flags().String("debug", getEnvOrDefault("NOF_DEBUG", ""), "Enable debug categories (comma-separated: all,prompt,ollama,relay,processing,nomatch)")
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

	if err := filterMessages(config); err != nil {
		log.Fatal(err)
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

func filterMessages(config Config) error {
	debugLog(config, "relay", "Connecting to relay: %s", config.RelayURL)
	conn, err := connectToRelay(config.RelayURL)
	if err != nil {
		return fmt.Errorf("failed to connect to relay: %w", err)
	}
	defer conn.Close()
	debugLog(config, "relay", "Connected to relay successfully")

	debugLog(config, "relay", "Subscribing to events (kind:1)")
	if err := subscribeToEvents(conn); err != nil {
		return fmt.Errorf("failed to subscribe: %w", err)
	}
	debugLog(config, "relay", "Subscription sent successfully")

	processed := 0
	matched := 0

	debugLog(config, "processing", "Starting message processing loop (max_processed=%d, max_matched=%d)", config.MaxProcessed, config.MaxMatched)
	for processed < config.MaxProcessed && matched < config.MaxMatched {
		debugLog(config, "relay", "Reading message from relay...")
		msg, err := readNostrMessage(conn)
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
				score = r.RelevanceScore
				reason = r.Reason
			}
			printMessage(msg.Event, processed, matched, score, reason)
			debugLog(config, "processing", "Match found! Total matches: %d", matched)
		} else if config.Debug["nomatch"] {
			printNonMatchMessage(msg.Event, response, config)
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

func buildSimplePrompt(query, content string) string {
	return fmt.Sprintf(`Task: Determine if a message passes a filter.

Filter: %s
Input message: %s

Return only this JSON: {"match": true/false}`, query, content)
}

func buildRelevancePrompt(query, content string) string {
	return fmt.Sprintf(`Task: Determine if a message passes a filter.

Filter: %s
Input message: %s

Return only this JSON:
{
  "relevance_score": [number 0-100],
  "match": [true or false],
  "reason": "[one sentence]"
}`, query, content)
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
	
	debugLog(config, "ollama", "Request JSON: %s", string(jsonData))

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

	debugLog(config, "ollama", "Raw response: %s", ollamaResp.Response)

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
		return r.RelevanceScore >= config.Threshold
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
			header = fmt.Sprintf("B%02d/%02d #%04d/#%03d [%3d] %s %-12s event:%s",
				batchNum, batchIdx, processedNum, matchedNum, score, timestamp, npub, eventID)
		} else {
			// Simple mode without score
			header = fmt.Sprintf("B%02d/%02d #%04d/#%03d      %s %-12s event:%s",
				batchNum, batchIdx, processedNum, matchedNum, timestamp, npub, eventID)
		}
	} else {
		// Single message mode
		if score >= 0 {
			// Relevance mode with score
			header = fmt.Sprintf("#%04d/#%03d [%3d] %s %-12s event:%s",
				processedNum, matchedNum, score, timestamp, npub, eventID)
		} else {
			// Simple mode without score
			header = fmt.Sprintf("#%04d/#%03d      %s %-12s event:%s",
				processedNum, matchedNum, timestamp, npub, eventID)
		}
	}
	
	fmt.Println(header)
	
	// Print reason if available
	if reason != "" {
		fmt.Printf("  REASON: %s\n", reason)
	}
	
	// Print content (indented)
	content := event.Content
	// Replace newlines with spaces for cleaner output
	content = strings.ReplaceAll(content, "\n", " ")
	if len(content) > 200 {
		content = content[:197] + "..."
	}
	fmt.Printf("  %s\n", content)
	fmt.Println()
}

func printMatchedMessage(event *NostrEvent, response interface{}, config Config) {
	var score int = -1
	var reason string

	switch r := response.(type) {
	case SimpleMatchResponse:
		reason = r.Reason
	case RelevanceResponse:
		score = r.RelevanceScore
		reason = r.Reason
	}

	// Note: processedNum and matchedNum would need to be passed in for full functionality
	// For now, using placeholder values
	printMessage(event, 0, 0, score, reason)
}

func runPrompt(cmd *cobra.Command, args []string) {
	query, _ := cmd.Flags().GetString("query")
	mode, _ := cmd.Flags().GetString("mode")
	content, _ := cmd.Flags().GetString("content")

	if content == "" {
		content = "This is a sample message content for demonstration purposes."
	}

	var prompt string
	if mode == "simple" {
		prompt = buildSimplePrompt(query, content)
	} else {
		prompt = buildRelevancePrompt(query, content)
	}

	fmt.Println("=== LLM Prompt ===")
	fmt.Println(prompt)
	fmt.Println("=== End of Prompt ===")
}

func printNonMatchMessage(event *NostrEvent, response interface{}, config Config) {
	timestamp := time.Unix(event.CreatedAt, 0).Format("15:04:05")

	// Truncate content for single-line display
	content := event.Content
	displayLength := 60
	if config.Cutoff > 0 && config.Cutoff < displayLength {
		displayLength = config.Cutoff
	}
	if len(content) > displayLength {
		content = content[:displayLength-3] + "..."
	}
	// Replace newlines with spaces
	content = strings.ReplaceAll(content, "\n", " ")

	switch r := response.(type) {
	case SimpleMatchResponse:
		reason := "no match"
		if r.Reason != "" {
			reason = r.Reason
			if len(reason) > 40 {
				reason = reason[:37] + "..."
			}
		}
		fmt.Printf("[%s] <%s> %s\n", timestamp, reason, content)
	case RelevanceResponse:
		fmt.Printf("[%s] (score: %d) <%s> %s\n",
			timestamp, r.RelevanceScore, r.PrimaryTopic, content)
	}
}

func runBatch(cmd *cobra.Command, args []string) {
	debugStr, _ := cmd.Flags().GetString("debug")
	debugCategories := parseDebugCategories(debugStr)
	mode, _ := cmd.Flags().GetString("mode")
	threshold, _ := cmd.Flags().GetInt("threshold")
	verbose, _ := cmd.Flags().GetBool("verbose")

	if mode != "simple" && mode != "relevance" {
		log.Fatal("Invalid mode. Must be 'simple' or 'relevance'")
	}

	batchSize, _ := cmd.Flags().GetInt("batch-size")
	batchTimeout, _ := cmd.Flags().GetDuration("batch-timeout")
	maxBatches, _ := cmd.Flags().GetInt("max-batches")

	config := Config{
		Query:        cmd.Flag("query").Value.String(),
		RelayURL:     cmd.Flag("relay").Value.String(),
		OllamaURL:    cmd.Flag("ollama-url").Value.String(),
		Model:        cmd.Flag("model").Value.String(),
		Mode:         mode,
		Threshold:    threshold,
		Debug:        debugCategories,
	}

	debugLog(config, "relay", "Connecting to relay: %s", config.RelayURL)
	conn, err := connectToRelay(config.RelayURL)
	if err != nil {
		log.Fatalf("Failed to connect to relay: %v", err)
	}
	defer conn.Close()

	debugLog(config, "relay", "Subscribing to events (kind:1)")
	if err := subscribeToEvents(conn); err != nil {
		log.Fatalf("Failed to subscribe: %v", err)
	}

	batchNumber := 0
	totalProcessed := 0
	totalMatched := 0

	for maxBatches == 0 || batchNumber < maxBatches {
		batch, err := collectBatch(conn, config, batchSize, batchTimeout)
		if err != nil {
			log.Fatalf("Error collecting batch: %v", err)
		}

		if len(batch.Messages) == 0 {
			debugLog(config, "processing", "Empty batch, continuing...")
			continue
		}

		batchNumber++
		batch.BatchNumber = batchNumber
		batchProcessedBase := totalProcessed
		totalProcessed += len(batch.Messages)

		matches, err := processBatch(config, batch)
		if err != nil {
			log.Fatalf("Error processing batch: %v", err)
		}

		matchCount := len(matches)
		
		if matchCount > 0 || verbose {
			displayBatchResults(batch, matches, batchProcessedBase, totalMatched)
		}
		
		totalMatched += matchCount
	}

	// Print final statistics
	if totalProcessed > 0 {
		percentage := float64(totalMatched) / float64(totalProcessed) * 100
		fmt.Fprintf(os.Stderr, "\nBatches: %d, Messages: %d, Matches: %d (%.1f%%)\n", 
			batchNumber, totalProcessed, totalMatched, percentage)
	}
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
			msg, err := readNostrMessage(conn)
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

	if config.Mode == "simple" {
		prompt.WriteString(fmt.Sprintf("Analyze the following batch of %d Nostr messages for content matching: \"%s\"\n\n", 
			len(batch.Messages), config.Query))
		prompt.WriteString("For each message, determine if it matches the query.\n\n")
		prompt.WriteString("Messages:\n")
		
		for i, msg := range batch.Messages {
			prompt.WriteString(fmt.Sprintf("---\nMessage %d:\n%s\n---\n", i, msg.Content))
		}
		
		prompt.WriteString("\nRespond with JSON:\n")
		prompt.WriteString("{\n")
		prompt.WriteString("  \"matches\": [\n")
		prompt.WriteString("    {\n")
		prompt.WriteString("      \"index\": <message_index>,\n")
		prompt.WriteString("      \"matches\": true/false,\n")
		prompt.WriteString("      \"reasoning\": \"<brief explanation>\"\n")
		prompt.WriteString("    }\n")
		prompt.WriteString("  ],\n")
		prompt.WriteString("  \"summary\": \"<optional batch-level insights>\"\n")
		prompt.WriteString("}\n")
	} else {
		prompt.WriteString(fmt.Sprintf("Score the relevance (0-100) of each Nostr message to: \"%s\"\n\n", config.Query))
		prompt.WriteString("Messages:\n")
		
		for i, msg := range batch.Messages {
			prompt.WriteString(fmt.Sprintf("---\nMessage %d:\n%s\n---\n", i, msg.Content))
		}
		
		prompt.WriteString("\nRespond with JSON:\n")
		prompt.WriteString("{\n")
		prompt.WriteString("  \"scores\": [\n")
		prompt.WriteString("    {\n")
		prompt.WriteString("      \"index\": <message_index>,\n")
		prompt.WriteString("      \"score\": <0-100>,\n")
		prompt.WriteString("      \"reasoning\": \"<brief explanation>\"\n")
		prompt.WriteString("    }\n")
		prompt.WriteString("  ],\n")
		prompt.WriteString("  \"summary\": \"<optional batch-level insights>\"\n")
		prompt.WriteString("}\n")
	}

	return prompt.String()
}

type BatchMatchInfo struct {
	Index     int
	Score     int
	Reasoning string
}

func processBatch(config Config, batch *MessageBatch) ([]BatchMatchInfo, error) {
	batch.ProcessedAt = time.Now()
	
	prompt := buildBatchPrompt(config, batch)
	debugLog(config, "prompt", "Batch prompt:\n%s", prompt)

	ollamaEndpoint := strings.TrimRight(config.OllamaURL, "/") + "/api/generate"
	client := &http.Client{Timeout: 60 * time.Second}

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

	debugLog(config, "ollama", "Batch response: %s", ollamaResp.Response)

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

func displayBatchResults(batch *MessageBatch, matches []BatchMatchInfo, batchProcessedBase int, totalMatchedBase int) {
	for i, match := range matches {
		if match.Index >= len(batch.Messages) {
			continue
		}
		
		event := &batch.Messages[match.Index]
		processedNum := batchProcessedBase + match.Index + 1
		matchedNum := totalMatchedBase + i + 1
		
		printMessageWithBatch(event, processedNum, matchedNum, match.Score, match.Reasoning, 
			batch.BatchNumber, match.Index + 1)
	}
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		log.Fatal(err)
	}
}
