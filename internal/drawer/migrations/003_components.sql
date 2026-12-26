CREATE TABLE components (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    category_id bigint NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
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
CREATE INDEX components_category ON components(category_id);
CREATE INDEX components_package ON components(package);
CREATE INDEX components_lcsc ON components(lcsc_code);
CREATE INDEX components_primary_value ON components(primary_value_kind,primary_value_si);
CREATE INDEX components_attributes ON components USING gin(attributes);

ALTER TABLE slots
    ADD COLUMN component_id bigint REFERENCES components(id) ON DELETE SET NULL,
    ADD COLUMN quantity integer CHECK (quantity >= 0);
CREATE INDEX slots_component ON slots(component_id) WHERE component_id IS NOT NULL;
