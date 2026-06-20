CREATE TABLE purchase_requests (
  id TEXT PRIMARY KEY,
  item_name TEXT NOT NULL,
  quantity INTEGER NOT NULL CHECK (quantity > 0),
  unit TEXT NOT NULL,
  budget_cents INTEGER NOT NULL CHECK (budget_cents >= 0),
  required_date TEXT NOT NULL,
  requester TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('quoting', 'ordered')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX idx_purchase_requests_status ON purchase_requests(status);
CREATE INDEX idx_purchase_requests_created_at ON purchase_requests(created_at);

CREATE TABLE supplier_quotes (
  id TEXT PRIMARY KEY,
  request_id TEXT NOT NULL REFERENCES purchase_requests(id) ON DELETE CASCADE,
  supplier_name TEXT NOT NULL,
  unit_price_cents INTEGER NOT NULL CHECK (unit_price_cents > 0),
  freight_cents INTEGER NOT NULL CHECK (freight_cents >= 0),
  lead_days INTEGER NOT NULL CHECK (lead_days > 0),
  payment_terms TEXT NOT NULL,
  valid_until TEXT NOT NULL,
  remark TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX idx_supplier_quotes_request_id ON supplier_quotes(request_id);
CREATE INDEX idx_supplier_quotes_total_hint ON supplier_quotes(request_id, unit_price_cents, freight_cents);

CREATE TABLE purchase_orders (
  id TEXT PRIMARY KEY,
  order_no TEXT NOT NULL UNIQUE,
  request_id TEXT NOT NULL REFERENCES purchase_requests(id),
  quote_id TEXT NOT NULL REFERENCES supplier_quotes(id),
  supplier_name TEXT NOT NULL,
  total_cents INTEGER NOT NULL CHECK (total_cents > 0),
  expected_delivery_date TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('created')),
  created_at TEXT NOT NULL
);

CREATE INDEX idx_purchase_orders_request_id ON purchase_orders(request_id);
CREATE INDEX idx_purchase_orders_created_at ON purchase_orders(created_at);

INSERT INTO purchase_requests (
  id, item_name, quantity, unit, budget_cents, required_date, requester, note, status, created_at, updated_at
) VALUES (
  'req-seed-001', 'Industrial Tablets', 24, 'pcs', 960000, '2026-07-15', 'Ops Team',
  'Rugged tablets for warehouse receiving stations.', 'quoting', '2026-06-20T09:00:00Z', '2026-06-20T09:00:00Z'
);

INSERT INTO supplier_quotes (
  id, request_id, supplier_name, unit_price_cents, freight_cents, lead_days, payment_terms, valid_until, remark, created_at
) VALUES
  ('quote-seed-001', 'req-seed-001', 'Northwind Supply', 37200, 3500, 9, 'Net 30', '2026-07-01', 'Includes standard warranty.', '2026-06-20T09:10:00Z'),
  ('quote-seed-002', 'req-seed-001', 'Apex Devices', 36500, 5200, 12, '50% deposit', '2026-07-03', 'Lowest unit price but slower delivery.', '2026-06-20T09:15:00Z');
