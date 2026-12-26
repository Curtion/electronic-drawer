package localapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/Curtion/electronic-drawer/internal/drawer"
)

type placement struct {
	ComponentID *int64                 `json:"component_id"`
	Component   *drawer.ComponentPatch `json:"component"`
	Quantity    *int                   `json:"quantity"`
}

func (p placement) item(coord string) drawer.SlotFill {
	item := drawer.SlotFill{Coord: coord, Quantity: p.Quantity, ComponentID: p.ComponentID}
	if p.Component != nil {
		c := p.Component.Apply(drawer.Component{})
		item.Component = &c
	}
	return item
}

func batchItem(raw json.RawMessage) drawer.SlotFill {
	var input struct {
		placement
		Coord string `json:"coord"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		reason := "请检查条目的字段名与类型"
		var invalid *json.UnmarshalTypeError
		if errors.As(err, &invalid) && invalid.Field != "" {
			reason = invalid.Field + " 字段类型错误"
		}
		return drawer.SlotFill{Coord: input.Coord, FieldError: reason}
	}
	return input.item(input.Coord)
}

type writeResult struct {
	DryRun bool  `json:"dry_run,omitempty"`
	Count  int   `json:"count,omitempty"`
	ID     int64 `json:"id,omitempty"`
}

func registerWrites(data func(string, http.HandlerFunc), service *drawer.Service, onWrite func()) {
	saveBox := writeJSON(onWrite, func(r *http.Request, id int64, p drawer.BoxPatch) (writeResult, error) {
		saved, err := service.SaveBoxPatch(r.Context(), id, p)
		return writeResult{ID: saved}, err
	})
	data("POST /api/boxes", saveBox)
	data("PATCH /api/boxes/{id}", saveBox)
	type tagName struct {
		Name string `json:"name"`
	}
	data("POST /api/tags", writeJSON(onWrite, func(r *http.Request, _ int64, p tagName) (writeResult, error) {
		id, err := service.CreateTag(r.Context(), p.Name)
		return writeResult{ID: id}, err
	}))
	data("PATCH /api/tags/{id}", writeJSON(onWrite, func(r *http.Request, id int64, p tagName) (writeResult, error) {
		return writeResult{ID: id}, service.RenameTag(r.Context(), id, p.Name)
	}))
	type merge struct {
		SourceID int64 `json:"source_id"`
		TargetID int64 `json:"target_id"`
	}
	data("POST /api/tags/merge", writeJSON(onWrite, func(r *http.Request, _ int64, p merge) (writeResult, error) {
		return writeResult{}, service.MergeTags(r.Context(), p.SourceID, p.TargetID)
	}))
	type newComponent struct {
		drawer.ComponentPatch
		Force bool `json:"force"`
	}
	data("POST /api/components", writeJSON(onWrite, func(r *http.Request, _ int64, p newComponent) (writeResult, error) {
		id, err := service.CreateComponent(r.Context(), p.Apply(drawer.Component{}), p.Force)
		return writeResult{ID: id}, err
	}))
	data("PATCH /api/components/{id}", writeJSON(onWrite, func(r *http.Request, id int64, p drawer.ComponentPatch) (writeResult, error) {
		return writeResult{ID: id}, service.PatchComponent(r.Context(), id, p)
	}))
	type options struct {
		OnSimilar drawer.SimilarPolicy `json:"on_similar"`
		Overwrite bool                 `json:"overwrite"`
	}
	type single struct {
		placement
		options
	}
	data("PUT /api/boxes/{id}/slots/{coord}", writeJSON(onWrite, func(r *http.Request, id int64, p single) (writeResult, error) {
		batch := drawer.FillBatch{Items: []drawer.SlotFill{p.item(r.PathValue("coord"))}, Overwrite: p.Overwrite, OnSimilar: p.OnSimilar}
		return writeResult{}, service.FillSlots(r.Context(), id, batch)
	}))
	data("POST /api/boxes/{id}/slots/{coord}/clear", writeJSON(onWrite, func(r *http.Request, id int64, _ struct{}) (writeResult, error) {
		return writeResult{}, service.ClearAt(r.Context(), drawer.SlotAddress{BoxID: id, Coord: r.PathValue("coord")})
	}))
	type batchInput struct {
		options
		DryRun bool              `json:"dry_run"`
		Items  []json.RawMessage `json:"items"`
	}
	data("POST /api/boxes/{id}/slots/batch", writeJSON(onWrite, func(r *http.Request, id int64, p batchInput) (writeResult, error) {
		batch := drawer.FillBatch{DryRun: p.DryRun, Overwrite: p.Overwrite, OnSimilar: p.OnSimilar}
		for _, item := range p.Items {
			batch.Items = append(batch.Items, batchItem(item))
		}
		return writeResult{Count: len(p.Items), DryRun: p.DryRun}, service.FillSlots(r.Context(), id, batch)
	}))
	type move struct {
		From      drawer.SlotAddress `json:"from"`
		To        drawer.SlotAddress `json:"to"`
		AllowSwap bool               `json:"allow_swap"`
	}
	data("POST /api/slots/move-or-swap", writeJSON(onWrite, func(r *http.Request, _ int64, p move) (writeResult, error) {
		return writeResult{}, service.MoveAt(r.Context(), p.From, p.To, p.AllowSwap)
	}))
}

func writeJSON[T any](onWrite func(), save func(*http.Request, int64, T) (writeResult, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
			fail(w, 415, "请使用 application/json 提交请求")
			return
		}
		var id int64
		if raw := r.PathValue("id"); raw != "" {
			id, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || id < 1 {
				fail(w, 400, "ID 应为正整数")
				return
			}
		}
		var input *T
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || input == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
			fail(w, 400, "请提交单个 JSON 对象，检查字段名与类型")
			return
		}
		out, err := save(r, id, *input)
		if err != nil {
			writeError(w, err)
			return
		}
		if !out.DryRun && onWrite != nil {
			onWrite()
		}
		status := http.StatusOK
		if id == 0 && out.ID != 0 {
			status = http.StatusCreated
		}
		respond(w, status, out)
	}
}

func writeError(w http.ResponseWriter, err error) {
	var occupied drawer.OccupiedSlots
	if errors.As(err, &occupied) {
		respond(w, 409, map[string]any{"error": err.Error(), "coords": occupied})
		return
	}
	var issues *drawer.SlotConflicts
	if errors.As(err, &issues) {
		respond(w, 409, map[string]any{"error": err.Error(), "conflicts": issues.Conflicts})
		return
	}
	var similar *drawer.SimilarComponents
	if errors.As(err, &similar) {
		respond(w, 409, map[string]any{"error": err.Error(), "matches": similar.Matches})
		return
	}
	if drawer.IsConflict(err) {
		fail(w, 400, err.Error())
		return
	}
	fail(w, 500, "保存库存失败，请检查数据库连接后重试")
}
