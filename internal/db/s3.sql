-- Only S3 installations use these tables. The binding prevents a different
-- bucket from receiving deletes or uploads for the same library.
CREATE TABLE s3_destination (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    bucket TEXT NOT NULL,
    endpoint TEXT NOT NULL
);

-- A new original is Standard until its first storage operation.
CREATE TABLE s3_originals (
    object_key TEXT PRIMARY KEY NOT NULL REFERENCES media(object_key) ON DELETE CASCADE,
    storage_class TEXT NOT NULL CHECK (storage_class IN ('STANDARD','GLACIER','GLACIER_IR','DEEP_ARCHIVE')),
    completed_job_id TEXT
);
