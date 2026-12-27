-- Pertanyaan buyer yang jawabannya dijanjikan agen dari admin. Kosong bila tidak
-- ada yang menunggu; dikosongkan begitu owner membalas chatnya.
ALTER TABLE conversations ADD COLUMN question TEXT NOT NULL DEFAULT '';
