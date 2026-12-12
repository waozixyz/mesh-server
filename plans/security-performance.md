# Mesh security and performance plan

Keep legacy data readable through the planning horizon of 2027-11-22. Reassess compatibility with deployed clients and restored backups before changing that policy. This plan schedules no data migration or deletion. The existing verifier cutoff for legacy Daochi request signatures remains in effect. Preserve the existing database format, accounts, keys and durable cryptographic domains.

## Follow-on work

1. Use independent random content roots for a versioned client format. Define key IDs, authenticated recipient key wraps, restore behavior and old-client handling before writing the new format. Keep existing ciphertext readable under its original derivation. Coordinate client changes with the package owner first.
2. Specify owner or authorized delegate provenance for opt-in replica collections. Bind the record, operation, predecessor and ciphertext digest, then persist validation and replay state with the record. Keep explicitly trusted legacy collections compatible. Verify tombstones, expiry, unauthorized and malformed imports, duplicates, conflicting writes, offline catch-up and rollback before promotion.
3. Profile the encrypted sync paths against deterministic high-entropy fixtures and release-sized databases. Attribute SQLite lock time, database checkpoint stalls, encoding and compression before optimizing them. Keep durability and authorization unchanged across measurements. Coordinate any SQLite engine or package change separately.
