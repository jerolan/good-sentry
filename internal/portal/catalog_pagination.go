package portal

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const catalogMaxHits = 1000
const catalogMaxPageSize = 100

type catalogValue interface {
	string | time.Time | int64 | float64
}

type catalogItem[T catalogValue] struct {
	ID       int64
	Position T
	Document json.RawMessage
}

type datedCatalogItem = catalogItem[time.Time]

type catalogCursor[T catalogValue] struct {
	Position *T
	Offset   int
	Reverse  bool
	Keyset   catalogKeyset[T]
}

type catalogKeyset[T catalogValue] struct {
	Position *T
	ID       int64
}

func catalogQuery(query url.Values) (int, catalogCursor[time.Time], bool) {
	parsePosition := func(position string) (time.Time, bool) {
		value, _ := json.Marshal(position)
		return parseReleaseAPIDate(value)
	}
	parseKeyset := func(position string) (time.Time, bool) {
		value, err := time.Parse(time.RFC3339Nano, position)
		return value, err == nil
	}
	return readCatalogQuery(query, parsePosition, parseKeyset)
}

func catalogText(value string) (string, bool) {
	return value, utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func formatCatalogTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func readCatalogQuery[T catalogValue](query url.Values, parsePosition, parseKeyset func(string) (T, bool)) (int, catalogCursor[T], bool) {
	limit := 50
	if query.Has("limit") {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			return limit, catalogCursor[T]{}, false
		}
		if n != 0 {
			limit = max(0, min(n, catalogMaxPageSize))
		}
	}
	if !query.Has("cursor") {
		return limit, catalogCursor[T]{}, true
	}
	decoded, err := base64.StdEncoding.DecodeString(query.Get("cursor"))
	if err != nil {
		return limit, catalogCursor[T]{}, false
	}
	fields, err := url.ParseQuery(string(decoded))
	if err != nil {
		return limit, catalogCursor[T]{}, false
	}
	var cursor catalogCursor[T]
	if fields.Has("p") {
		position, valid := parsePosition(fields.Get("p"))
		if !valid {
			return limit, catalogCursor[T]{}, false
		}
		cursor.Position = &position
	}
	if fields.Has("t") || fields.Has("i") {
		position, valid := parseKeyset(fields.Get("t"))
		id, err := strconv.ParseInt(fields.Get("i"), 10, 64)
		if !valid || err != nil || id <= 0 {
			return limit, catalogCursor[T]{}, false
		}
		cursor.Keyset = catalogKeyset[T]{Position: &position, ID: id}
	}
	if fields.Has("o") {
		offset, err := strconv.Atoi(fields.Get("o"))
		if err != nil {
			return limit, catalogCursor[T]{}, false
		}
		cursor.Offset = max(0, min(offset, 100))
	}
	if fields.Has("r") {
		reverse, err := strconv.Atoi(fields.Get("r"))
		if err != nil {
			return limit, catalogCursor[T]{}, false
		}
		cursor.Reverse = reverse != 0
	}
	return limit, cursor, true
}

func datedCatalogPage(items []datedCatalogItem, limit int, cursor catalogCursor[time.Time]) (
	[]datedCatalogItem, *catalogCursor[time.Time], *catalogCursor[time.Time],
) {
	return catalogPage(items, limit, cursor)
}

func catalogPage[T catalogValue](items []catalogItem[T], limit int, cursor catalogCursor[T]) (
	[]catalogItem[T], *catalogCursor[T], *catalogCursor[T],
) {
	page := items[:min(len(items), limit)]
	previous, next := catalogLinks(page, items[len(page):], cursor)
	if cursor.Reverse {
		slices.Reverse(page)
	}
	return page, previous, next
}

func catalogLinks[T catalogValue](page, remaining []catalogItem[T], current catalogCursor[T]) (previous, next *catalogCursor[T]) {
	var onward, back *catalogCursor[T]
	if len(remaining) != 0 {
		onward = &catalogCursor[T]{Reverse: current.Reverse}
		boundary := remaining[0].Position
		if len(page) == 0 {
			onward.Position = &boundary
		} else {
			last := page[len(page)-1]
			onward.Keyset = catalogKeyset[T]{Position: &last.Position, ID: last.ID}
			// The reference reads the sort value and offset and ignores the keyset.
			index := len(page) - 1
			for index >= 0 && page[index].Position == boundary {
				index--
			}
			onward.Offset = len(page) - 1 - index
			if index >= 0 {
				onward.Position = &page[index].Position
			} else {
				onward.Position = current.Position
				onward.Offset += current.Offset
			}
		}
	}
	if current.Position != nil || current.Offset > 0 || current.Keyset.Position != nil {
		back = &catalogCursor[T]{Reverse: !current.Reverse, Position: current.Position}
		if len(page) > 0 {
			first := page[0]
			back.Position = &first.Position
			back.Keyset = catalogKeyset[T]{Position: &first.Position, ID: first.ID}
			if current.Offset > 0 {
				// Changing direction at a tied boundary starts just beyond the
				// displayed ties and skips the copies already on this page.
				index := 1
				for index < len(page) && page[index].Position == page[0].Position {
					index++
				}
				back.Offset = index
				switch {
				case index < len(page):
					back.Position = &page[index].Position
				case len(remaining) > 0:
					back.Position = &remaining[0].Position
				default:
					back.Position = nil
				}
			}
		}
	}
	if current.Reverse {
		return onward, back
	}
	return back, onward
}

func catalogLink[T catalogValue](publicURL url.URL, relation string, cursor *catalogCursor[T], format func(T) string) string {
	if cursor == nil {
		return fmt.Sprintf(`<%s>; rel="%s"; results="false"`, publicURL.String(), relation)
	}
	value := catalogCursorValue(cursor, format)
	query := publicURL.Query()
	query.Set("cursor", value)
	publicURL.RawQuery = query.Encode()
	return fmt.Sprintf(`<%s>; rel="%s"; results="true"; cursor="%s"`, publicURL.String(), relation, value)
}

func catalogCursorValue[T catalogValue](cursor *catalogCursor[T], format func(T) string) string {
	fields := url.Values{}
	if cursor.Position != nil {
		fields.Set("p", format(*cursor.Position))
	}
	if cursor.Reverse {
		fields.Set("r", "1")
	}
	if cursor.Offset > 0 {
		fields.Set("o", strconv.Itoa(cursor.Offset))
	}
	if cursor.Keyset.Position != nil {
		fields.Set("t", format(*cursor.Keyset.Position))
		fields.Set("i", strconv.FormatInt(cursor.Keyset.ID, 10))
	}
	return base64.StdEncoding.EncodeToString([]byte(fields.Encode()))
}

func writeCatalogHeaders[T catalogValue](w http.ResponseWriter, r *http.Request, publicURL url.URL, hits int, previous, next *catalogCursor[T], format func(T) string) {
	publicURL.Path, publicURL.RawPath = r.URL.Path, r.URL.RawPath
	query := r.URL.Query()
	query.Del("cursor")
	publicURL.RawQuery = query.Encode()
	w.Header().Set("Link", catalogLink(publicURL, "previous", previous, format)+", "+catalogLink(publicURL, "next", next, format))
	w.Header().Set("X-Max-Hits", strconv.Itoa(catalogMaxHits))
	w.Header().Set("X-Hits", strconv.Itoa(hits))
}
