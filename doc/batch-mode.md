# Batch Processing Mode Design

## Overview

Batch processing mode allows NOF to collect multiple Nostr messages and analyze them together in a single LLM query. This improves efficiency by reducing the number of LLM calls and enables contextual analysis across multiple messages.

## Command Structure

### Batch Mode Flag

Batch processing is enabled by adding the `--batch` flag to the query command:

```bash
nof query --batch [flags]
```

### Arguments

| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--batch` | bool | false | Enable batch processing mode |
| `--batch-size` | int | 20 | Number of messages per batch |
| `--ollama-timeout` | duration | 60s | Timeout for Ollama API calls |
| `--query` | string | required | Filter query for analysis |
| `--relay` | string | required | Nostr relay WebSocket URL |
| `--ollama-url` | string | http://localhost:11434 | Ollama API endpoint |
| `--ollama-model` | string | qwen3:0.6b | Model for analysis |
| `--mode` | string | simple | Filter mode (simple/relevance) |
| `--threshold` | int | 60 | Relevance threshold (0-100) |
| `--max-processed` | int | 1000 | Maximum messages to process |
| `--max-matched` | int | 10 | Maximum matched messages to display |
| `--debug` | string | "" | Enable debug categories |

## Architecture

### Data Flow

1. **Message Collection Phase**
   - Connect to Nostr relay via WebSocket
   - Subscribe to text events (kind:1)
   - Collect messages into batch buffer
   - Process batch when buffer reaches `--batch-size`
   - Continue until `--max-processed` or `--max-matched` reached

2. **Batch Processing Phase**
   - Combine batch messages into single structured prompt
   - Send to Ollama for analysis (with `--ollama-timeout`)
   - Parse batch results
   - Display matching messages

3. **Result Display**
   - Show matched messages with batch info in header
   - Display compact final statistics
   - Stop when `--max-matched` reached

### Batch Message Structure

```go
type MessageBatch struct {
    Messages      []NostrMessage
    CollectedAt   time.Time
    ProcessedAt   time.Time
    BatchNumber   int
    TotalMessages int
}

type BatchResult struct {
    BatchNumber   int
    Matches       []MatchResult
    Summary       string
    ProcessTime   time.Duration
}

type MatchResult struct {
    MessageIndex  int
    PubKey       string
    NPub         string
    Content      string
    Timestamp    time.Time
    Score        int      // For relevance mode
    Reasoning    string
}
```

## LLM Query Format

### Simple Mode Prompt Template

```
Analyze the following batch of {{.BatchSize}} Nostr messages for content matching: "{{.Query}}"

For each message, determine if it matches the query.

Messages:
{{range $index, $msg := .Messages}}
---
Message {{$index}}:
{{$msg.Content}}
---
{{end}}

Respond with JSON:
{
  "matches": [
    {
      "index": <message_index>,
      "matches": true/false,
      "reasoning": "<brief explanation>"
    }
  ],
  "summary": "<optional batch-level insights>"
}
```

### Relevance Mode Prompt Template

```
Score the relevance (0-100) of each Nostr message to: "{{.Query}}"

Messages:
{{range $index, $msg := .Messages}}
---
Message {{$index}}:
{{$msg.Content}}
---
{{end}}

Respond with JSON:
{
  "scores": [
    {
      "index": <message_index>,
      "score": <0-100>,
      "reasoning": "<brief explanation>"
    }
  ],
  "summary": "<optional batch-level insights>"
}
```

## Implementation Details

### Batch Mode Behavior
- When `--batch` flag is set, messages are collected in batches
- Each batch of `--batch-size` messages is sent as a single LLM query
- Processing stops when either `--max-processed` or `--max-matched` is reached
- Batch info (B01/02) is included in message headers for tracking
- Final statistics show total batches, messages, and matches

## Example Usage

```bash
# Basic batch processing with default size (20)
nof query --batch --query "bitcoin" --relay wss://relay.damus.io

# Custom batch size with limits
nof query --batch --batch-size 50 --max-processed 200 --max-matched 10 \
  --query "security" --relay wss://relay.damus.io

# Relevance mode with high threshold
nof query --batch --mode relevance --threshold 85 \
  --query "programming golang" --relay wss://relay.damus.io

# With custom Ollama timeout for large batches
nof query --batch --batch-size 100 --ollama-timeout 2m \
  --query "nostr protocol" --relay wss://relay.damus.io
```

## Expected Output Format

```
B01/03 #0003/#001 [ 95] 14:30:22 npub1xyz1234 event:ab12cd34
  REASON: Direct mention of Bitcoin with technical context
  Just deployed a new Bitcoin Lightning node for instant payments...

B01/07 #0007/#002 [ 82] 14:31:45 npub1abc5678 event:ef56gh78
  REASON: Contains Bitcoin abbreviation and market discussion
  The crypto market is moving, BTC showing strength today...

B02/02 #0022/#003 [ 91] 14:35:12 npub1def9012 event:ij90kl12
  REASON: Discussion of blockchain technology
  Working on a new Nostr client with advanced filtering...

Batches: 5, Messages: 100, Matches: 12 (12.0%)
```

## Benefits

1. **Efficiency**: Reduces LLM API calls by factor of batch_size
2. **Context**: LLM can identify patterns across messages
3. **Performance**: Better throughput for high-volume analysis
4. **Cost**: Lower API costs for paid LLM services
5. **Insights**: Batch-level summaries provide temporal patterns

## Considerations

- Memory usage increases with batch size
- Processing continues seamlessly with regular limits (`--max-processed`, `--max-matched`)
- Ollama timeout configurable for large batches
- JSON parsing robustness for LLM responses
- Batch mode integrates naturally with existing query workflow