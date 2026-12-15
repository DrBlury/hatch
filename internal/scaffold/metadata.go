package scaffold

import (
	"bytes"

	"gopkg.in/yaml.v3"
)

// Updating the recipe appends list entries, and adding a method extends an
// existing path. Keep comments attached to the same keys and sequence items.
func withComments(previous, encoded []byte) ([]byte, error) {
	if !bytes.Contains(previous, []byte("#")) {
		return encoded, nil
	}
	var old, next yaml.Node
	if err := yaml.Unmarshal(previous, &old); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(encoded, &next); err != nil {
		return nil, err
	}
	transferComments(&old, &next)
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&next); err != nil {
		return nil, err
	}
	return b.Bytes(), enc.Close()
}

func transferComments(src, dst *yaml.Node) {
	dst.HeadComment, dst.LineComment, dst.FootComment = src.HeadComment, src.LineComment, src.FootComment
	if src.Kind != dst.Kind {
		return
	}
	if dst.Kind == yaml.MappingNode {
		keys := map[string]int{}
		for i := 0; i < len(src.Content); i += 2 {
			keys[src.Content[i].Value] = i
		}
		for i := 0; i < len(dst.Content); i += 2 {
			if j, ok := keys[dst.Content[i].Value]; ok {
				transferComments(src.Content[j], dst.Content[i])
				transferComments(src.Content[j+1], dst.Content[i+1])
			}
		}
		return
	}
	for i := 0; i < min(len(src.Content), len(dst.Content)); i++ {
		transferComments(src.Content[i], dst.Content[i])
	}
}
