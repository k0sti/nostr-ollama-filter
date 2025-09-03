# Nostr-Ollama Filter (NOF) - Design Specification

## 1. Overview

Nostr-Ollama Filter (NOF) is a command-line utility that filters Nostr protocol messages using AI-powered natural language understanding. The system connects to Nostr relays, subscribes to text events, and uses a local Large Language Model (LLM) via Ollama to determine which messages match a user-specified query.

## 2. Functional Requirements

### 2.1 Core Functionality
- Connect to a Nostr relay via WebSocket protocol
- Subscribe to text note events (kind: 1)
- Process each message through an LLM to determine relevance
- Display matched messages with metadata
- Provide summary statistics upon completion

### 2.2 Filtering Modes

#### Simple Mode
- Binary classification: match or no match
- Query: Natural language description of desired content
- Response: Boolean match with explanation

#### Relevance Mode
- Scored relevance from 0-100
- Configurable threshold for matches (default: 60)
- Response: Score, match status, and topic summary

## 3. Command-Line Interface

### 3.1 Basic Usage
```
nof [options]
```

### 3.2 Configuration Options

| Parameter           | Environment Variable | Default                | Required | Description                                      |
|-------------------|---------------------|------------------------|----------|--------------------------------------------------|
| `--query`         | `NOF_QUERY`         | -                      | Yes      | Natural language query for filtering            |
| `--relay`         | `NOF_RELAY_URL`     | -                      | Yes      | WebSocket URL of Nostr relay                    |
| `--ollama`        | `NOF_OLLAMA_URL`    | http://localhost:11434 | No       | Ollama API endpoint                             |
| `--model`         | `NOF_OLLAMA_MODEL`  | phi4-mini              | No       | LLM model identifier                            |
| `--max-processed` | `NOF_MAX_PROCESSED` | 1000                   | No       | Maximum messages to process                     |
| `--max-matched`   | `NOF_MAX_MATCHED`   | 10                     | No       | Stop after finding N matches                    |
| `--mode`          | `NOF_MODE`          | simple                 | No       | Filtering mode (simple/relevance)               |
| `--threshold`     | `NOF_THRESHOLD`     | 60                     | No       | Min score to display (relevance mode)           |
| `--verbose`       | `NOF_VERBOSE`       | false                  | No       | Output results even when there is no match      |
| `--debug`         | `NOF_DEBUG`         | false                  | No       | Enable debug logging                            |

### 3.3 Environment Configuration
- Support reading from `.env` file in working directory
- Environment variables take precedence over `.env` file
- Command-line arguments take precedence over environment variables

## 4. Output Specification

### 4.1 Matched Message Format
```
--- Match Found ---
Time: YYYY-MM-DD HH:MM:SS
Author: [npub identifier]
Event ID: [event identifier]
Reason: [LLM explanation]
[Relevance Score: XX] (relevance mode only)
Content:
[Full message content]
--- End ---
```

### 4.2 Display Modes
- **Normal mode**: Display only matched messages (or those above threshold in relevance mode)
- **Verbose mode** (`--verbose`): Display all processed messages with compact formatting
  - Non-matches shown as single line with timestamp, reason/score, and truncated content
  - Matches shown with full formatting as in 4.1

### 4.3 Final Summary
Display on stderr after processing completes:
```
Matched X/Y messages (Z.Z%)
```

## 5. LLM Prompting Strategy

### 5.1 Simple Mode Prompt Template
```
You are a content filter. Determine if this message is relevant to the query.

A message is RELEVANT if it:
- Discusses topics directly related to the query
- Contains information someone searching for the query would find useful
- Has meaningful connection to the query intent

Query: [QUERY]
Message: [MESSAGE]

Respond: {"match": true/false}
```

### 5.2 Relevance Mode Prompt Template
```
You are a content relevance scorer. Rate how well this message relates to the query.

Query: [USER_QUERY]
Message: [MESSAGE]

Evaluate based on:
1. Topic relevance (primary focus)
2. Keyword presence (secondary)
3. Overall semantic connection

Respond with JSON:
{
  "relevance_score": 0-100,
  "match": true/false (true if score >= 60),
  "primary_topic": "brief topic description"
}
```

## 6. Processing Logic

### 6.1 Main Processing Loop
1. Connect to Nostr relay
2. Send subscription request for text events
3. For each received message:
   - Skip if not kind:1 (text note)
   - Increment processed counter
   - Send to LLM for evaluation
   - If match (or score >= threshold): display and increment matched counter
   - Continue until limits reached
4. Display final statistics

### 6.2 Termination Conditions
- Processed message limit reached (`--max-processed`)
- Matched message limit reached (`--max-matched`)
- User interruption (SIGINT/Ctrl+C)
- Connection error or critical failure

## 7. Error Handling

### 7.1 Required Error Cases
- Invalid or unreachable relay URL
- Ollama API unavailable
- Invalid LLM model specified
- Malformed JSON responses
- WebSocket connection drops
- LLM timeout (30 second default)

### 7.2 Error Output Format
- Errors output to stderr
- Include timestamp and error category
- Continue processing on non-critical errors
- Exit with non-zero code on critical errors

## 8. Performance Considerations

- Non-blocking message reception from relay
- Configurable LLM timeout
- Process messages sequentially to maintain order
- Limit message content sent to LLM (configurable max length)
- Cache LLM connection for multiple queries