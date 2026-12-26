package drawer

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/Curtion/electronic-drawer/internal/value"
	"github.com/jackc/pgx/v5"
)

type ValueOrder int

const (
	Ascending ValueOrder = iota + 1
	Descending
)

type SearchQuery struct {
	Keywords         string
	CategoryID       int64
	Packages         []string
	Attributes       map[string][]string
	InBoxOnly        bool
	Minimum, Maximum string
	Order            ValueOrder
}

type FilterOptions struct {
	Packages   []string
	Attributes map[string][]string
}

const categoryScope = `($1::bigint=0 OR c.category_id=$1 OR c.category_id IN (SELECT id FROM categories WHERE parent_id=$1))`

// Aggregate across the selected category and its children. Suggested presets
// and removed attribute keys are not candidates for inventory filtering.
func (s *Service) FilterOptions(ctx context.Context, categoryID int64) (FilterOptions, error) {
	opts := FilterOptions{Attributes: map[string][]string{}}
	rows, err := s.pool.Query(ctx, `
        WITH scope AS (
            SELECT c.package,c.attributes,cat.attribute_schema FROM components c
            JOIN categories cat ON cat.id=c.category_id WHERE `+categoryScope+`
        ),
        choices AS (
            SELECT '' AS key, package AS value FROM scope
            UNION ALL
            SELECT a->>'key',attributes->>(a->>'key') FROM scope, jsonb_array_elements(attribute_schema) a
            WHERE a->>'key' IN (SELECT attr->>'key' FROM categories, jsonb_array_elements(attribute_schema) attr WHERE id=$1)
        )
        SELECT key,array_agg(DISTINCT value ORDER BY value) FROM choices WHERE value<>'' GROUP BY key`, categoryID)
	if err != nil {
		return opts, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var values []string
		if err := rows.Scan(&key, &values); err != nil {
			return opts, err
		}
		if key == "" {
			opts.Packages = values
		} else {
			opts.Attributes[key] = values
		}
	}
	return opts, rows.Err()
}

type Location struct {
	Slot
	BoxName string
}

type SearchResult struct {
	Component
	Locations []Location
}

const locationsSQL = `(SELECT jsonb_agg(jsonb_build_object(
    'ID', s.id, 'BoxID', b.id, 'BoxName', b.name, 'Row', s.row_index,
    'Col', s.col_index, 'Quantity', s.quantity) ORDER BY b.id,s.row_index,s.col_index)
    FROM slots s JOIN boxes b ON b.id=s.box_id WHERE s.component_id=c.id)`

type params []any

func (args *params) bind(v any) string {
	*args = append(*args, v)
	return "$" + strconv.Itoa(len(*args))
}

// An ambiguous marking such as 4u7 can denote either a capacitance or an inductance.
// Keep bare package numbers such as 0603 available to text search.
func keyword(args *params, word, hint string) string {
	kind, si, parsed := value.Parse(word, hint)
	kinds := []string{kind}
	if !parsed && strings.ContainsAny(word, "uUµμnNpPm") {
		_, si, parsed = value.Parse(word, "capacitance")
		kinds = []string{"capacitance", "inductance"}
	}
	literal := args.bind(word)
	term := "lower(" + literal + ")"
	raw := "strpos(lower(c.primary_value_raw)," + term + ")>0"
	if parsed {
		// A child may interpret a bare marking differently from its parent.
		// Keep the exact, case-sensitive spelling searchable (m and M differ).
		raw = "c.primary_value_raw=" + literal +
			" OR (c.primary_value_kind=ANY(" + args.bind(kinds) + ") AND c.primary_value_si=" + args.bind(si) + ")" +
			" OR (c.primary_value_si IS NULL AND " + raw + ")"
	}
	return `(strpos(lower(concat_ws(' ',c.model,c.package,c.lcsc_code,c.notes)),` + term + `)>0
        OR EXISTS (SELECT FROM jsonb_array_elements(cat.attribute_schema) a WHERE strpos(lower(c.attributes->>(a->>'key')),` + term + `)>0)
        OR ` + raw + ")"
}

func (s *Service) Search(ctx context.Context, q SearchQuery) (results []SearchResult, err error) {
	defer func() {
		var validation conflict
		if err != nil && !errors.As(err, &validation) {
			err = errors.New("无法检索，请检查网络后刷新")
		}
	}()
	args := params{q.CategoryID}
	conditions := []string{categoryScope}
	var hint string
	if q.CategoryID != 0 {
		err := s.pool.QueryRow(ctx, "SELECT coalesce(default_quantity_kind,'') FROM categories WHERE id=$1", q.CategoryID).Scan(&hint)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, conflict("分类已被删除，请刷新后重试")
		}
		if err != nil {
			return nil, err
		}
	}
	order := "c.id DESC"
	q.Minimum, q.Maximum = strings.TrimSpace(q.Minimum), strings.TrimSpace(q.Maximum)
	if q.Minimum != "" || q.Maximum != "" || q.Order != 0 {
		if hint == "" {
			return nil, conflict("请先选择具有主值量纲的分类")
		}
		comparable := "c.primary_value_kind=" + args.bind(hint)
		if q.Minimum != "" || q.Maximum != "" {
			conditions = append(conditions, comparable)
			lowKind, low, okLow := value.Parse(q.Minimum, hint)
			highKind, high, okHigh := value.Parse(q.Maximum, hint)
			if q.Minimum != "" {
				if !okLow || lowKind != hint {
					return nil, conflict("主值下限无效，请检查数值和单位")
				}
				conditions = append(conditions, "c.primary_value_si>="+args.bind(low))
			}
			if q.Maximum != "" {
				if !okHigh || highKind != hint {
					return nil, conflict("主值上限无效，请检查数值和单位")
				}
				if okLow && low > high {
					return nil, conflict("主值下限不能大于上限")
				}
				conditions = append(conditions, "c.primary_value_si<="+args.bind(high))
			}
		}
		if q.Order != 0 {
			direction := "ASC"
			if q.Order == Descending {
				direction = "DESC"
			}
			order = "CASE WHEN " + comparable + " THEN c.primary_value_si END " + direction + " NULLS LAST, " + order
		}
	}
	if len(q.Packages) > 0 {
		conditions = append(conditions, "c.package=ANY("+args.bind(q.Packages)+")")
	}
	for key, values := range q.Attributes {
		if len(values) > 0 {
			param := args.bind(key) + "::text"
			conditions = append(conditions, param+" IN (SELECT a->>'key' FROM jsonb_array_elements(cat.attribute_schema) a)",
				"(c.attributes->>"+param+")=ANY("+args.bind(values)+")")
		}
	}
	if q.InBoxOnly {
		conditions = append(conditions, "EXISTS(SELECT FROM slots WHERE component_id=c.id)")
	}
	for _, word := range strings.Fields(q.Keywords) {
		conditions = append(conditions, keyword(&args, word, hint))
	}
	rows, err := s.pool.Query(ctx, `SELECT `+componentJSON+`,`+locationsSQL+`
        FROM components c JOIN categories cat ON cat.id=c.category_id WHERE `+strings.Join(conditions, " AND ")+`
        ORDER BY `+order, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SearchResult, error) {
		var result SearchResult
		err := row.Scan(&result.Component, &result.Locations)
		return result, err
	})
}
