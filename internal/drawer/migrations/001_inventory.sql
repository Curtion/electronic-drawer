CREATE TABLE tags (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL CHECK (name <> '' AND name !~ '^[[:space:]]|[[:space:]]$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX tags_name ON tags (lower(name));

INSERT INTO tags (name) VALUES
    ('电阻'), ('排阻'), ('电容'), ('电感'), ('磁珠'), ('滤波'), ('二极管'), ('三极管'),
    ('MOS管'), ('芯片'), ('电源管理'), ('LDO'), ('接口'), ('逻辑'), ('存储器'),
    ('光耦'), ('隔离'), ('LED'), ('晶振'), ('开关'), ('连接器'), ('贴片'), ('直插')
ON CONFLICT DO NOTHING;

CREATE TABLE components (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    package text NOT NULL DEFAULT '',
    model text NOT NULL DEFAULT '',
    lcsc_code text,
    primary_value_raw text NOT NULL DEFAULT '',
    primary_value_kind text CHECK (primary_value_kind IN
        ('resistance','capacitance','inductance','frequency','voltage','current')),
    primary_value_si double precision,
    attributes jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(attributes) = 'object'),
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (model ~ '[^[:space:]]' OR primary_value_raw ~ '[^[:space:]]'),
    CHECK ((primary_value_kind IS NULL) = (primary_value_si IS NULL))
);
CREATE INDEX components_package ON components(package);
CREATE INDEX components_lcsc ON components(lcsc_code);
CREATE INDEX components_primary_value ON components(primary_value_kind,primary_value_si);
CREATE INDEX components_attributes ON components USING gin(attributes);

CREATE TABLE component_tags (
    component_id bigint REFERENCES components(id) ON DELETE CASCADE,
    tag_id bigint REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (component_id, tag_id)
);
CREATE INDEX component_tags_tag ON component_tags(tag_id);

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
    component_id bigint REFERENCES components(id) ON DELETE SET NULL,
    quantity integer CHECK (quantity >= 0),
    row_index integer NOT NULL CHECK (row_index >= 1),
    col_index integer NOT NULL CHECK (col_index >= 1),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (box_id, row_index, col_index)
);
CREATE INDEX slots_component ON slots(component_id) WHERE component_id IS NOT NULL;
