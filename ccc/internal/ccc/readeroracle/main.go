// Command readeroracle prints one source session as the inherited AgentsView reader answered it.
//
// The native checks compare a conversion with this read. The reader is the one owner of what a native
// format means (docs/core-design/README.md, "one owner per half"), so a harness that re-derived a
// format's response semantics in its own language could only disagree with the expectation it verifies
// against. The command writes the reader's own Conversation document as one JSON object on stdout.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
)

func main() {
	provider := flag.String("provider", "", "the provider identifier the reference names")
	session := flag.String("session", "", "that provider's identifier for the session")
	flag.Parse()
	if *provider == "" || *session == "" {
		fmt.Fprintln(os.Stderr, "readeroracle: -provider and -session are required")
		os.Exit(2)
	}
	cfg, err := config.LoadReadOnly()
	if err != nil {
		fmt.Fprintln(os.Stderr, "readeroracle: reading the AgentsView configuration:", err)
		os.Exit(1)
	}
	conversation, err := read(context.Background(), cfg, ccc.Ref{Provider: *provider, ID: *session})
	if err != nil {
		fmt.Fprintln(os.Stderr, "readeroracle:", err)
		os.Exit(1)
	}
	if err := writeDocument(os.Stdout, conversation); err != nil {
		fmt.Fprintln(os.Stderr, "readeroracle:", err)
		os.Exit(1)
	}
}

// read answers one reference from the provider set the configuration enables.
func read(ctx context.Context, cfg config.Config, ref ccc.Ref) (ccc.Conversation, error) {
	return ccc.NewSourceReader(cfg).Read(ctx, ref)
}

// writeDocument writes the reader's own document as one JSON object, the shape the checks parse.
func writeDocument(w io.Writer, conversation ccc.Conversation) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(conversation)
}
