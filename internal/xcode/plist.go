package xcode

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
)

// readPlist reads an XML property list, as plutil -convert xml1 writes one:
// a dict as map[string]any, an array as []any, true and false as bool, and
// any other value as its text.
func readPlist(data []byte) (any, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	start, err := next(d)
	if err != nil {
		return nil, err
	}
	if start.Name.Local != "plist" {
		return nil, fmt.Errorf("<%s> where <plist> should be", start.Name.Local)
	}
	top, err := next(d)
	if err != nil {
		return nil, err
	}
	return readValue(d, top)
}

// errEnd is the end of the element a value was looked for in.
var errEnd = errors.New("no value")

// next is the next element d starts, refusing an element's end before one.
func next(d *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return xml.StartElement{}, io.ErrUnexpectedEOF
		}
		if err != nil {
			return xml.StartElement{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return t, nil
		case xml.EndElement:
			return xml.StartElement{}, errEnd
		}
	}
}

// readValue reads the value start begins.
func readValue(d *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "dict":
		return readDict(d)
	case "array":
		return readArray(d)
	case "true", "false":
		return start.Name.Local == "true", d.Skip()
	case "string", "integer", "real", "date", "data":
		var text string
		err := d.DecodeElement(&text, &start)
		return text, err
	}
	return nil, fmt.Errorf("<%s> isn't a property list's value", start.Name.Local)
}

func readDict(d *xml.Decoder) (map[string]any, error) {
	dict := map[string]any{}
	for {
		start, err := next(d)
		if errors.Is(err, errEnd) {
			return dict, nil
		}
		if err != nil {
			return nil, err
		}
		var key string
		if start.Name.Local != "key" {
			return nil, fmt.Errorf("<%s> where a dict's <key> should be", start.Name.Local)
		}
		if err := d.DecodeElement(&key, &start); err != nil {
			return nil, err
		}
		valueStart, err := next(d)
		if err != nil {
			return nil, fmt.Errorf("the key %s: %w", key, err)
		}
		if dict[key], err = readValue(d, valueStart); err != nil {
			return nil, err
		}
	}
}

func readArray(d *xml.Decoder) ([]any, error) {
	var items []any
	for {
		start, err := next(d)
		if errors.Is(err, errEnd) {
			return items, nil
		}
		if err != nil {
			return nil, err
		}
		item, err := readValue(d, start)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
}
