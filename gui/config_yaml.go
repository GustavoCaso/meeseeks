package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/GustavoCaso/meeseeks/internal/config"
)

const yamlIndent = 2

var (
	errNotMapping      = errors.New("the configuration must be a YAML mapping with a programs list")
	errProgramsNotList = errors.New("programs must be a list")
)

// revisionOf identifies the content of a config file.
func revisionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func programNotFound(name string) error {
	return fmt.Errorf("program %q is not in the configuration", name)
}

// programsNode parses data and returns the document and its programs sequence,
// creating both when they are missing. Edits never validate the result.
func programsNode(data []byte) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("failed to parse YAML config: %w", err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		doc = yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}},
		}
	}

	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, errNotMapping
	}

	var list *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "programs" {
			continue
		}
		value := root.Content[i+1]
		if value.Kind == yaml.ScalarNode && value.Tag == "!!null" {
			value = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			root.Content[i+1] = value
		}
		if value.Kind != yaml.SequenceNode {
			return nil, nil, errProgramsNotList
		}
		list = value
		break
	}
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "programs"}, list)
	}

	list.Style &^= yaml.FlowStyle
	return &doc, list, nil
}

// programIndex returns the index of the program called name, or -1.
func programIndex(list *yaml.Node, name string) int {
	for i, item := range list.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(item.Content); j += 2 {
			if item.Content[j].Value == "name" && item.Content[j+1].Value == name {
				return i
			}
		}
	}
	return -1
}

// upsertProgram adds program to the configuration, or replaces the program called
// originalName in place. Comments outside the replaced program are kept.
func upsertProgram(
	data []byte,
	originalName string,
	program config.ProgramConfig,
) ([]byte, error) {
	doc, list, err := programsNode(data)
	if err != nil {
		return nil, err
	}

	var item yaml.Node
	if err = item.Encode(program); err != nil {
		return nil, fmt.Errorf("failed to encode program: %w", err)
	}

	if originalName == "" {
		list.Content = append(list.Content, &item)
		return encodeYAML(doc)
	}

	i := programIndex(list, originalName)
	if i < 0 {
		return nil, programNotFound(originalName)
	}
	old := list.Content[i]
	item.HeadComment = old.HeadComment
	item.LineComment = old.LineComment
	item.FootComment = old.FootComment
	list.Content[i] = &item
	return encodeYAML(doc)
}

// removeProgram deletes the program called name from the configuration.
func removeProgram(data []byte, name string) ([]byte, error) {
	doc, list, err := programsNode(data)
	if err != nil {
		return nil, err
	}

	i := programIndex(list, name)
	if i < 0 {
		return nil, programNotFound(name)
	}
	list.Content = slices.Delete(list.Content, i, i+1)
	return encodeYAML(doc)
}

func encodeYAML(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(yamlIndent)
	if err := encoder.Encode(doc); err != nil {
		return nil, fmt.Errorf("failed to encode config: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("failed to encode config: %w", err)
	}
	return buf.Bytes(), nil
}
