-- CloudGate migration 004: encrypted password copies for local superadmin recovery.
-- Authentication continues to use the independent Argon2id password_hash.
ALTER TABLE accounts ADD COLUMN password_ciphertext BLOB;
