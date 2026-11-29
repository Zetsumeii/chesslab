-- PGN symbols (NAGs) of a repertoire move, as space-separated numbers in
-- PGN order, e.g. '6 14' for ?! and ⩲.
ALTER TABLE repertoire_moves ADD COLUMN nags TEXT NOT NULL DEFAULT '';
