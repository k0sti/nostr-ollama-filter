
### 1. Overview

This document outlines the technical design for `nostr-ollama-filter` (NOF), a command-line utility. The program connects to a Nostr relay, retrieves text-based event messages (`kind: 1`), and uses a local Ollama-powered Large Language Model (LLM) to filter these messages against a user-provided query. Matched messages are printed to standard output, and a final summary of the operation is displayed upon completion (matched count / total count, also as percentage).

### 2. Command-Line Interface (CLI)

Enviroment variables are read from .env file or environment.

Command: ```nof [mode] [options]```

Two modes:
- simple - Query with single boolean response
- relevance - Query with more detailed response

CLI Arguments and Environment Variables:

| Argument              | Environment Variable | Default                | Description                                        |
| --------------------- | -------------------- | ---------------------- | -------------------------------------------------- |
| `--query <QUERY>`     | `NOF_QUERY`          | [required]             | Natural-language query for the LLM to filter by.   |
| `--max-processed <N>` | `NOF_MAX_PROCESSED`  | 1000                   | Maximum number of processed messages.              |
| `--max-matched <N>`   | `NOF_MAX_MATCHED`    | 10                     | Maximum number of matched messages.                |
| `--relay`             | `NOF_RELAY_URL`      | [required]             | Nostr relay URL (WebSocket).                       |
| `--ollama`            | `NOF_OLLAMA_URL`     | http://localhost:11434 | Ollama API endpoint (OpenAI-compatible or native). |
| `--model`             | `NOF_OLLAMA_MODEL`   | phi                    | LLM model to use on the Ollama server.             |
| `--debug`             |                      |                        | Enable debug logging                               |

### 3. Core Implementation Details

#### Nostr Client

- Subscription:
  - Send `REQ` with a filter specifying `{"kinds": [1]}` for text notes.

### Ollama API Client

- Endpoint: Use the configured `OLLAMA_API_URL`. 
- Disable streaming for a single, atomic response.

#### Query in 'simple' mode:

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

#### Query in 'relevance' mode:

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

