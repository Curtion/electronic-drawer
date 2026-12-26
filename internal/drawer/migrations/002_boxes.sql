CREATE TABLE boxes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE CHECK (name <> '' AND name !~ '^[[:space:]]|[[:space:]]$'),
    rows integer NOT NULL CHECK (rows >= 1),
    cols integer NOT NULL CHECK (cols >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE slots (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    box_id bigint NOT NULL REFERENCES boxes(id) ON DELETE CASCADE,
    row_index integer NOT NULL CHECK (row_index >= 1),
    col_index integer NOT NULL CHECK (col_index >= 1),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (box_id, row_index, col_index)
);
