package drawer

import (
	"context"
	"errors"
	"slices"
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
	Dimension        string
	Tags             []string
	Packages         []string
	Attributes       map[string][]string
	InBoxOnly        bool
	Minimum, Maximum string
	Order            ValueOrder
}

type FilterOptions struct {
	Tags       []Tag
	Packages   []string
	Attributes map[string][]string
}

// PostgreSQL array containment ignores repeated selections. A missing tag
// still constrains the search until the user clears that selection.
func tagScope(args *params, names []string) string {
	if len(names) == 0 {
		return "true"
	}
	trimmed := make([]string, len(names))
	for i, name := range names {
		trimmed[i] = strings.TrimSpace(name)
	}
	return `ARRAY(SELECT lower(name) FROM unnest(` + args.bind(trimmed) + `::text[]) name)
	    <@ ARRAY(SELECT lower(t.name) FROM component_tags ct JOIN tags t ON t.id=ct.tag_id WHERE ct.component_id=c.id)`
}

func (s *Service) FilterOptions(ctx context.Context, selected []string) (FilterOptions, error) {
	tags, err := s.Tags(ctx)
	if err != nil {
		return FilterOptions{}, err
	}
	opts := FilterOptions{Tags: tags, Attributes: map[string][]string{}}
	var args params
	scope := tagScope(&args, selected)
	rows, err := s.pool.Query(ctx, `
        WITH scope AS (
            SELECT c.package,c.attributes FROM components c WHERE `+scope+`
        ),
        choices AS (
            SELECT '' AS key, package AS value FROM scope
            UNION ALL
            SELECT key,value FROM scope, jsonb_each_text(attributes)
        )
        SELECT key,array_agg(DISTINCT value ORDER BY value) FROM choices WHERE value<>'' GROUP BY key`, args...)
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

// Dimension is inferred from comparable matches before applying the range,
// so an empty interval does not hide the controls needed to adjust it.
type SearchResults struct {
	Rows      []SearchResult
	Dimension string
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
		_, si, parsed = value.Parse(word, value.Capacitance)
		kinds = []string{value.Capacitance, value.Inductance}
	}
	literal := args.bind(word)
	term := "lower(" + literal + ")"
	raw := "strpos(lower(c.primary_value_raw)," + term + ")>0"
	if parsed {
		// Keep the exact, case-sensitive spelling searchable (m and M differ).
		raw = "c.primary_value_raw=" + literal +
			" OR (c.primary_value_kind=ANY(" + args.bind(kinds) + ") AND c.primary_value_si=" + args.bind(si) + ")" +
			" OR (c.primary_value_si IS NULL AND " + raw + ")"
	}
	return `(strpos(lower(concat_ws(' ',c.model,c.package,c.lcsc_code,c.notes)),` + term + `)>0
        OR EXISTS (SELECT FROM component_tags ct JOIN tags t ON t.id=ct.tag_id
            WHERE ct.component_id=c.id AND strpos(lower(t.name),` + term + `)>0)
        OR EXISTS (SELECT FROM jsonb_each_text(c.attributes) WHERE strpos(lower(value),` + term + `)>0)
        OR ` + raw + ")"
}

const ErrDimensionRequired = conflict("当前范围没有唯一的主值量纲，请选择量纲后再筛选或排序")

func (s *Service) Search(ctx context.Context, q SearchQuery) (results SearchResults, err error) {
	defer func() {
		var validation conflict
		if err != nil && !errors.As(err, &validation) {
			err = errors.New("无法检索，请检查网络后刷新")
		}
	}()
	if q.Dimension != "" && !value.ValidDimension(q.Dimension) {
		return results, conflict("无效的主值量纲")
	}
	results.Dimension = q.Dimension
	if q.Order != 0 && q.Order != Ascending && q.Order != Descending {
		return results, conflict("无效的主值排序")
	}

	var args params
	conditions := []string{tagScope(&args, q.Tags)}
	if len(q.Packages) > 0 {
		conditions = append(conditions, "c.package=ANY("+args.bind(q.Packages)+")")
	}
	for key, values := range q.Attributes {
		if len(values) > 0 {
			param := args.bind(key) + "::text"
			conditions = append(conditions, "(c.attributes->>"+param+")=ANY("+args.bind(values)+")")
		}
	}
	if q.InBoxOnly {
		conditions = append(conditions, "EXISTS(SELECT FROM slots WHERE component_id=c.id)")
	}

	// Apply words with a clear meaning first, so both "4700 电阻" and
	// "电阻 4700" can interpret the bare number as a resistance.
	var markings []string
	for _, word := range strings.Fields(q.Keywords) {
		if q.Dimension == "" && value.NeedsHint(word) {
			markings = append(markings, word)
		} else {
			conditions = append(conditions, keyword(&args, word, q.Dimension))
		}
	}
	infer := func(scope []string, bindings params) (string, error) {
		var kind string
		err := s.pool.QueryRow(ctx, `SELECT CASE WHEN min(primary_value_kind)=max(primary_value_kind)
			THEN min(primary_value_kind) ELSE '' END FROM components c WHERE `+
			strings.Join(scope, " AND "), bindings...).Scan(&kind)
		return kind, err
	}
	if len(markings) > 0 {
		base, err := infer(conditions, args)
		if err != nil {
			return results, err
		}
		// In mixed stock, a numeric package like 0603 can still identify
		// the dimension of 4700. Use the other words in either order.
		baseScope, baseArgs := slices.Clip(conditions), slices.Clip(args)
		for i, word := range markings {
			hint := base
			if hint == "" && len(markings) > 1 {
				scope, bindings := baseScope, baseArgs
				for j, other := range markings {
					if i != j {
						scope = append(scope, keyword(&bindings, other, ""))
					}
				}
				hint, err = infer(scope, bindings)
				if err != nil {
					return results, err
				}
			}
			conditions = append(conditions, keyword(&args, word, hint))
		}
	}
	order := "c.id DESC"
	q.Minimum, q.Maximum = strings.TrimSpace(q.Minimum), strings.TrimSpace(q.Maximum)
	if q.Minimum != "" || q.Maximum != "" || q.Order != 0 {
		if q.Dimension == "" {
			results.Dimension, err = infer(conditions, args)
			if err != nil {
				return results, err
			}
		}
		if results.Dimension == "" {
			return results, ErrDimensionRequired
		}
		comparable := "c.primary_value_kind=" + args.bind(results.Dimension)
		if q.Minimum != "" || q.Maximum != "" {
			conditions = append(conditions, comparable)
			lowKind, low, okLow := value.Parse(q.Minimum, results.Dimension)
			highKind, high, okHigh := value.Parse(q.Maximum, results.Dimension)
			if q.Minimum != "" {
				if !okLow || lowKind != results.Dimension {
					return results, conflict("主值下限无效，请检查数值和单位")
				}
				conditions = append(conditions, "c.primary_value_si>="+args.bind(low))
			}
			if q.Maximum != "" {
				if !okHigh || highKind != results.Dimension {
					return results, conflict("主值上限无效，请检查数值和单位")
				}
				if okLow && low > high {
					return results, conflict("主值下限不能大于上限")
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
	rows, err := s.pool.Query(ctx, `SELECT `+componentJSON+`,`+locationsSQL+`
        FROM components c WHERE `+strings.Join(conditions, " AND ")+`
        ORDER BY `+order, args...)
	if err != nil {
		return results, err
	}
	results.Rows, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (SearchResult, error) {
		var result SearchResult
		err := row.Scan(&result.Component, &result.Locations)
		return result, err
	})
	// When no interval or sorting was requested, use the rows already
	// fetched and avoid a second round trip on every background refresh.
	if results.Dimension == "" {
		for _, row := range results.Rows {
			if row.PrimaryValueKind == "" {
				continue
			}
			if results.Dimension != "" && results.Dimension != row.PrimaryValueKind {
				results.Dimension = ""
				break
			}
			results.Dimension = row.PrimaryValueKind
		}
	}
	return results, err
}
