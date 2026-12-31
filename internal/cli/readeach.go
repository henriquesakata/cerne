package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// docList is the documents --doc names, comma-separated; none is one read of no
// document.
func docList(doc string) []string {
	docs := strings.FieldsFunc(doc, func(r rune) bool { return r == ',' || r == ' ' })
	if len(docs) == 0 {
		return []string{""}
	}
	return docs
}

// readEach runs read once per id and document, in order (F-0805). One read is
// left as it is. With several, a failure does not stop the others, the error
// names each one that failed, and asJSON gathers the outputs in one array.
func readEach(cmd *cobra.Command, ids, docs []string, asJSON bool, read func(id, doc string) error) error {
	total := len(ids) * len(docs)
	if total == 1 {
		return read(ids[0], docs[0])
	}
	w := cmd.OutOrStdout()
	defer cmd.SetOut(w)
	var failed []error
	objects := []json.RawMessage{}
	for _, id := range ids {
		for _, doc := range docs {
			var buf bytes.Buffer
			if asJSON {
				cmd.SetOut(&buf)
			}
			if err := read(id, doc); err != nil {
				label := id
				if doc != "" {
					label += " --doc " + doc
				}
				if !strings.HasPrefix(err.Error(), label+": ") {
					err = fmt.Errorf("%s: %w", label, err)
				}
				failed = append(failed, err)
			} else if asJSON {
				objects = append(objects, bytes.TrimSpace(buf.Bytes()))
			}
		}
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(objects); err != nil {
			return err
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d of %d not shown:\n%w", len(failed), total, errors.Join(failed...))
	}
	return nil
}
