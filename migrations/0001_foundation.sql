CREATE TABLE foundation_media (
    id text PRIMARY KEY,
    path text NOT NULL UNIQUE CHECK (path <> '')
);
