package fakemac

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// value is a property list's value: its element, as plist XML names it
// (dict, array, string, integer, real, true, false, date or data); its
// text, as plutil writes it, a data's bytes undecoded; and what an array or
// a dict holds.
type value struct {
	kind  string
	text  string
	items []value
	dict  map[string]value
}

// readPlist reads a property list, XML or JSON, refusing what plutil does.
func readPlist(text string) (value, error) {
	if trimmed := strings.TrimSpace(text); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return readJSON(text)
	}
	return readXML(text)
}

// readXML reads a property list's XML: its one value, inside <plist> or
// alone.
func readXML(text string) (value, error) {
	d := xml.NewDecoder(strings.NewReader(text))
	start, err := firstElement(d)
	if err != nil {
		return value{}, err
	}
	wrapped := start.Name.Local == "plist"
	if wrapped {
		if start, err = firstElement(d); err != nil {
			return value{}, err
		}
	}
	v, err := readValue(d, start)
	if err != nil {
		return value{}, err
	}
	return v, readEnd(d, wrapped)
}

// firstElement is the next element's start, past the declaration, the
// DOCTYPE, comments and space.
func firstElement(d *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := d.Token()
		if err != nil {
			return xml.StartElement{}, unexpectedEOF(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return t, nil
		case xml.EndElement:
			return xml.StartElement{}, errors.New("no value")
		case xml.CharData:
			if err := onlySpace(t); err != nil {
				return xml.StartElement{}, err
			}
		}
	}
}

// readEnd reads what follows the one value: </plist>, where it was
// wrapped, and nothing else but space and comments.
func readEnd(d *xml.Decoder, wrapped bool) error {
	for {
		tok, err := d.Token()
		switch {
		case errors.Is(err, io.EOF) && !wrapped:
			return nil
		case err != nil:
			return unexpectedEOF(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return errors.New("encountered unexpected element (plist can only include one object)")
		case xml.EndElement:
			wrapped = false
		case xml.CharData:
			if err := onlySpace(t); err != nil {
				return err
			}
		}
	}
}

// onlySpace refuses text where plist XML holds elements alone.
func onlySpace(text xml.CharData) error {
	if trimmed := bytes.TrimSpace(text); len(trimmed) > 0 {
		return fmt.Errorf("encountered unexpected character %c while looking for open tag", trimmed[0])
	}
	return nil
}

func unexpectedEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return errors.New("encountered unexpected EOF")
	}
	return err
}

// readValue reads the value start opens.
func readValue(d *xml.Decoder, start xml.StartElement) (value, error) {
	kind := start.Name.Local
	switch kind {
	case "dict":
		return readDict(d)
	case "array":
		return readArray(d)
	}
	opened := d.InputOffset()
	text, err := leafText(d, kind)
	if err != nil {
		return value{}, err
	}
	switch kind {
	case "string", "date":
		return value{kind: kind, text: text}, nil
	case "true", "false":
		if text != "" {
			return value{}, fmt.Errorf("encountered non-empty <%s>", kind)
		}
		return value{kind: kind}, nil
	case "integer":
		return readInteger(text)
	case "real":
		return readReal(text)
	case "data":
		// <data/> ends where it begins, as <data></data> doesn't: plutil
		// refuses the one and reads the other as no bytes.
		if d.InputOffset() == opened {
			return value{}, errors.New("encountered empty <data>")
		}
		return readData(text), nil
	}
	return value{}, fmt.Errorf("encountered unknown tag %s", kind)
}

// leafText is the text of the element kind, which holds no element.
func leafText(d *xml.Decoder, kind string) (string, error) {
	var text strings.Builder
	for {
		tok, err := d.Token()
		if err != nil {
			return "", unexpectedEOF(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return "", fmt.Errorf("encountered unexpected element inside <%s>", kind)
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			return text.String(), nil
		}
	}
}

// readDict reads a dict's keys, each followed by its value: the last given
// where a key is given twice.
func readDict(d *xml.Decoder) (value, error) {
	dict := map[string]value{}
	for {
		start, end, err := nextElement(d)
		switch {
		case err != nil:
			return value{}, err
		case end:
			return value{kind: "dict", dict: dict}, nil
		case start.Name.Local != "key":
			return value{}, errors.New("found non-key inside <dict>")
		}
		key, err := leafText(d, "key")
		if err != nil {
			return value{}, err
		}
		start, end, err = nextElement(d)
		switch {
		case err != nil:
			return value{}, err
		case end:
			return value{}, errors.New("value missing for key inside <dict>")
		}
		if dict[key], err = readValue(d, start); err != nil {
			return value{}, err
		}
	}
}

func readArray(d *xml.Decoder) (value, error) {
	array := value{kind: "array"}
	for {
		start, end, err := nextElement(d)
		switch {
		case err != nil:
			return value{}, err
		case end:
			return array, nil
		}
		item, err := readValue(d, start)
		if err != nil {
			return value{}, err
		}
		array.items = append(array.items, item)
	}
}

// nextElement is the next element a dict or an array holds, or its end.
func nextElement(d *xml.Decoder) (start xml.StartElement, end bool, err error) {
	for {
		tok, err := d.Token()
		if err != nil {
			return xml.StartElement{}, false, unexpectedEOF(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return t, false, nil
		case xml.EndElement:
			return xml.StartElement{}, true, nil
		case xml.CharData:
			if err := onlySpace(t); err != nil {
				return xml.StartElement{}, false, err
			}
		}
	}
}

// space is what plutil skips before an integer or a real.
const space = " \t\r\n"

// readInteger reads an integer as plutil does: space first, then decimal,
// or hex after 0x, a sign before either; signed down to -2^63, unsigned up
// to 2^64-1; nothing after it, not even space.
func readInteger(text string) (value, error) {
	s := strings.TrimLeft(text, space)
	negative := strings.HasPrefix(s, "-")
	if s != "" && (s[0] == '-' || s[0] == '+') {
		s = s[1:]
	}
	base := 10
	if hex, isHex := strings.CutPrefix(strings.ToLower(s), "0x"); isHex {
		s, base = hex, 16
	}
	n, err := strconv.ParseUint(s, base, 64)
	switch {
	case strings.TrimLeft(text, space) == "":
		return value{}, errors.New("encountered empty <integer>")
	case err != nil:
		return value{}, fmt.Errorf("can't read <integer>%s</integer>", text)
	case negative && n > 1<<63:
		return value{}, errors.New("integer underflow in <integer>")
	case negative && n > 0:
		return value{kind: "integer", text: "-" + strconv.FormatUint(n, 10)}, nil
	}
	return value{kind: "integer", text: strconv.FormatUint(n, 10)}, nil
}

// readReal reads a real as plutil does: space first, then a number,
// infinity among them, too large for a float or not.
func readReal(text string) (value, error) {
	f, err := strconv.ParseFloat(strings.TrimLeft(text, space), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return value{}, fmt.Errorf("can't read <real>%s</real>", text)
	}
	return realValue(f), nil
}

// realValue is f as plutil writes a real: C's %.17g, but zero as 0.0,
// infinity as +infinity or -infinity, and NaN as nan.
func realValue(f float64) value {
	text := strconv.FormatFloat(f, 'g', 17, 64)
	switch {
	case f == 0:
		text = "0.0"
	case math.IsInf(f, 1):
		text = "+infinity"
	case math.IsInf(f, -1):
		text = "-infinity"
	case math.IsNaN(f):
		text = "nan"
	}
	return value{kind: "real", text: text}
}

// readData reads data's base64 as plutil does: what isn't base64 skipped,
// and a group of four left part-way, or one that can't be read, ending it.
func readData(text string) value {
	kept := strings.Map(func(r rune) rune {
		if strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=", r) {
			return r
		}
		return -1
	}, text)
	var data []byte
	for group := range slices.Chunk([]byte(kept), 4) {
		decoded, err := base64.StdEncoding.DecodeString(string(group))
		if err != nil {
			break
		}
		data = append(data, decoded...)
	}
	return value{kind: "data", text: string(data)}
}

// readJSON reads a property list's JSON, its one value, a number with a
// point or an exponent a real, a name given twice its last value.
func readJSON(text string) (value, error) {
	d := jsontext.NewDecoder(strings.NewReader(text), jsontext.AllowDuplicateNames(true))
	v, err := readJSONValue(d)
	if err != nil {
		return value{}, err
	}
	if _, err := d.ReadToken(); !errors.Is(err, io.EOF) {
		return value{}, errors.New("JSON text holds more than one value")
	}
	return v, nil
}

func readJSONValue(d *jsontext.Decoder) (value, error) {
	switch d.PeekKind() {
	case jsontext.KindBeginObject:
		return readJSONObject(d)
	case jsontext.KindBeginArray:
		return readJSONArray(d)
	case jsontext.KindNumber:
		raw, err := d.ReadValue()
		if err != nil {
			return value{}, err
		}
		if bytes.ContainsAny(raw, ".eE") {
			return readReal(string(raw))
		}
		return readInteger(string(raw))
	case jsontext.KindString:
		tok, err := d.ReadToken()
		return value{kind: "string", text: tok.String()}, err
	case jsontext.KindTrue, jsontext.KindFalse:
		tok, err := d.ReadToken()
		return value{kind: strconv.FormatBool(tok.Bool())}, err
	case jsontext.KindNull:
		return value{}, errors.New("JSON null has no property list type")
	case jsontext.KindInvalid, jsontext.KindEndObject, jsontext.KindEndArray:
	}
	_, err := d.ReadToken()
	return value{}, cmp.Or(err, errors.New("no JSON value"))
}

func readJSONObject(d *jsontext.Decoder) (value, error) {
	if _, err := d.ReadToken(); err != nil {
		return value{}, err
	}
	dict := map[string]value{}
	for d.PeekKind() != jsontext.KindEndObject {
		key, err := d.ReadToken()
		if err != nil {
			return value{}, err
		}
		if dict[key.String()], err = readJSONValue(d); err != nil {
			return value{}, err
		}
	}
	_, err := d.ReadToken()
	return value{kind: "dict", dict: dict}, err
}

func readJSONArray(d *jsontext.Decoder) (value, error) {
	if _, err := d.ReadToken(); err != nil {
		return value{}, err
	}
	array := value{kind: "array"}
	for d.PeekKind() != jsontext.KindEndArray {
		item, err := readJSONValue(d)
		if err != nil {
			return value{}, err
		}
		array.items = append(array.items, item)
	}
	_, err := d.ReadToken()
	return array, err
}

// canonical is v as plutil -convert xml1 writes it: its declaration and
// DOCTYPE, a tab a level, a dict's keys in order.
func canonical(v value) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	writeValue(&b, v, 0)
	b.WriteString("</plist>\n")
	return b.String()
}

func writeValue(b *strings.Builder, v value, depth int) {
	indent := strings.Repeat("\t", depth)
	empty := len(v.items) == 0 && len(v.dict) == 0
	switch {
	case v.kind == "true" || v.kind == "false" || (empty && (v.kind == "dict" || v.kind == "array")):
		b.WriteString(indent + "<" + v.kind + "/>\n")
	case v.kind == "array":
		b.WriteString(indent + "<array>\n")
		for _, item := range v.items {
			writeValue(b, item, depth+1)
		}
		b.WriteString(indent + "</array>\n")
	case v.kind == "dict":
		b.WriteString(indent + "<dict>\n")
		for _, key := range slices.Sorted(maps.Keys(v.dict)) {
			b.WriteString(indent + "\t<key>" + escapeXML(key) + "</key>\n")
			writeValue(b, v.dict[key], depth+1)
		}
		b.WriteString(indent + "</dict>\n")
	case v.kind == "data":
		writeData(b, v.text, depth)
	default:
		b.WriteString(indent + "<" + v.kind + ">" + escapeXML(v.text) + "</" + v.kind + ">\n")
	}
}

// writeData writes data as plutil does: its base64 on lines of their own,
// each at its depth, but no deeper than 8 tabs, and 76 columns wide, less 8
// for each of those tabs.
func writeData(b *strings.Builder, data string, depth int) {
	indent, lines := strings.Repeat("\t", depth), strings.Repeat("\t", min(depth, 8))
	encoded := base64.StdEncoding.EncodeToString([]byte(data))
	b.WriteString(indent + "<data>\n")
	for line := range slices.Chunk([]byte(encoded), 76-8*min(depth, 8)) {
		b.WriteString(lines + string(line) + "\n")
	}
	b.WriteString(indent + "</data>\n")
}

// escapeXML is text as plist XML writes it.
func escapeXML(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}
