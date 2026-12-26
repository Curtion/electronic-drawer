CREATE TABLE categories (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parent_id bigint REFERENCES categories(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (name <> '' AND name = btrim(name)),
    default_quantity_kind text CHECK (default_quantity_kind IN
        ('resistance','capacitance','inductance','frequency','voltage','current')),
    attribute_schema jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(attribute_schema) = 'array'),
    sort_order integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (parent_id <> id),
    UNIQUE (parent_id, name)
);
CREATE UNIQUE INDEX categories_root_name ON categories(name) WHERE parent_id IS NULL;

-- Each child starts with its own editable copy of the family template.
WITH families (pos, name, kind, attrs, children) AS (VALUES
    (10, '电阻', 'resistance', '[
        {"key":"tolerance","label":"精度","presets":["±0.1%","±0.5%","1%","5%"]},
        {"key":"power","label":"功率","presets":["1/16W","1/10W","1/8W","1/4W","1/2W","1W"]}
    ]', ARRAY['贴片电阻','直插电阻','可调电阻','热敏电阻']),
    (20, '电容', 'capacitance', '[
        {"key":"voltage","label":"耐压","presets":["6.3V","10V","16V","25V","50V","100V"]},
        {"key":"dielectric","label":"介质","presets":["C0G","X5R","X7R","Y5V"]}
    ]', ARRAY['贴片陶瓷电容','铝电解电容','钽电容','薄膜电容']),
    (30, '电感', 'inductance', '[
        {"key":"saturation_current","label":"饱和电流","presets":["0.5A","1A","2A","3A","5A"]},
        {"key":"dc_resistance","label":"直流电阻","presets":["10mΩ","50mΩ","100mΩ"]}
    ]', ARRAY['功率电感','贴片电感','共模电感']),
    (40, '芯片', NULL, '[
        {"key":"function","label":"功能说明","presets":[]},
        {"key":"operating_voltage","label":"工作电压","presets":["1.8V","3.3V","5V","12V"]}
    ]', ARRAY['微控制器','电源管理芯片','运算放大器','逻辑芯片','接口芯片','存储器']),
    (50, '二极管', NULL, '[
        {"key":"type","label":"类型","presets":["肖特基","整流","稳压","快恢复"]},
        {"key":"voltage","label":"耐压","presets":["20V","40V","100V","1000V"]},
        {"key":"current","label":"电流","presets":["0.1A","1A","3A"]}
    ]', ARRAY['整流二极管','肖特基二极管','稳压二极管','TVS 管']),
    (60, '晶体管', NULL, '[
        {"key":"type","label":"类型","presets":["NPN","PNP","N 沟道","P 沟道"]},
        {"key":"voltage","label":"耐压","presets":["20V","30V","60V","100V"]},
        {"key":"current","label":"电流","presets":["0.1A","1A","5A","10A"]}
    ]', ARRAY['三极管','MOS 管','IGBT']),
    (70, 'LED', NULL, '[
        {"key":"color","label":"颜色","presets":["红","绿","蓝","黄","白","RGB"]}
    ]', ARRAY['贴片 LED','直插 LED','数码管']),
    (80, '晶振', 'frequency', '[
        {"key":"load_capacitance","label":"负载电容","presets":["8pF","12pF","15pF","18pF","20pF"]},
        {"key":"tolerance","label":"精度","presets":["10ppm","20ppm","30ppm","50ppm"]}
    ]', ARRAY['无源晶振','有源晶振']),
    (90, '连接器', NULL, '[
        {"key":"pitch","label":"间距","presets":["1.0mm","1.25mm","2.0mm","2.54mm"]},
        {"key":"pins","label":"针数","presets":["2","3","4","6","8","10","16","20"]}
    ]', ARRAY['排针','排母','接线端子','线对板连接器','USB 连接器'])
), roots AS (
    INSERT INTO categories (name, default_quantity_kind, attribute_schema, sort_order)
    SELECT name, kind, attrs::jsonb, pos FROM families
    RETURNING id, name
)
INSERT INTO categories (parent_id, name, default_quantity_kind, attribute_schema, sort_order)
SELECT r.id, c.name, f.kind, f.attrs::jsonb, c.pos
FROM roots r JOIN families f USING (name)
CROSS JOIN LATERAL unnest(f.children) WITH ORDINALITY AS c(name, pos);
