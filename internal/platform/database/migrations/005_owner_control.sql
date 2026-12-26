-- Owner bisa mengambil alih chat, membalas sendiri, dan menawarkan syarat lain
-- saat memutuskan approval.
ALTER TABLE conversations ADD COLUMN owner_handles INTEGER NOT NULL DEFAULT 0 CHECK (owner_handles IN (0, 1));

-- Syarat yang diizinkan owner sebagai ganti permintaan buyer: JSON domain.Offer.
ALTER TABLE approvals ADD COLUMN counter TEXT;

-- Dibangun ulang karena CHECK pengirim bertambah 'owner'.
CREATE TABLE new_messages (
    store_id        INTEGER NOT NULL REFERENCES stores(id),
    id              INTEGER PRIMARY KEY,
    conversation_id INTEGER NOT NULL,
    sender          TEXT    NOT NULL CHECK (sender IN ('buyer', 'agent', 'owner', 'system')),
    text            TEXT    NOT NULL,
    order_id        INTEGER UNIQUE,
    created_at      INTEGER NOT NULL,
    FOREIGN KEY (store_id, conversation_id) REFERENCES conversations(store_id, id),
    FOREIGN KEY (store_id, order_id) REFERENCES orders(store_id, id)
) STRICT;
INSERT INTO new_messages (store_id, id, conversation_id, sender, text, order_id, created_at)
    SELECT store_id, id, conversation_id, sender, text, order_id, created_at FROM messages;
DROP TABLE messages;
ALTER TABLE new_messages RENAME TO messages;
CREATE INDEX messages_conversation ON messages(conversation_id, id);
CREATE INDEX messages_store ON messages(store_id);
