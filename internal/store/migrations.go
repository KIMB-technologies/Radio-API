package store

// migrations are applied in order. Entry i upgrades the schema from version i
// to version i+1; the database stores the reached version in PRAGMA user_version.
// Never edit a migration that has been released, add a new entry instead.
// Foreign keys are off while they run (see migrate), so a table can be replaced: with them on, dropping the old one
// deletes the rows that refer to it. It also means that a DELETE does not cascade.
var migrations = []string{
	// 1: initial schema
	`
CREATE TABLE users (
	id            INTEGER PRIMARY KEY,
	username      TEXT    NOT NULL UNIQUE,
	password_hash TEXT    NOT NULL,
	is_admin      BOOLEAN NOT NULL DEFAULT FALSE CHECK (is_admin IN (0, 1))
);

-- login tokens, stored as hash only; never part of the JSON dump
CREATE TABLE tokens (
	token_hash TEXT    PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);

CREATE TABLE radios (
	id        INTEGER PRIMARY KEY,
	-- the account that manages this radio; NULL if unclaimed, deleting the account deletes the radio
	user_id   INTEGER REFERENCES users (id) ON DELETE CASCADE,
	mac       TEXT UNIQUE,
	-- RID as sent by JSON radios in the login headers
	r_id      TEXT UNIQUE,
	code      TEXT NOT NULL UNIQUE,
	-- secret of the utility routes (streams, logos): random when the radio is created, renewed on unclaim;
	-- never part of the JSON dump
	radio_token TEXT NOT NULL UNIQUE
);

-- a radio that uses the stations, podcasts, finished episodes and last streams of target_radio_id;
-- deleting the target unmerges it
CREATE TABLE radio_merges (
	radio_id        INTEGER PRIMARY KEY REFERENCES radios (id) ON DELETE CASCADE,
	target_radio_id INTEGER NOT NULL REFERENCES radios (id) ON DELETE CASCADE,
	CHECK (radio_id <> target_radio_id)
);

CREATE TABLE categories (
	id       INTEGER PRIMARY KEY,
	radio_id INTEGER NOT NULL REFERENCES radios (id) ON DELETE CASCADE,
	name     TEXT    NOT NULL,
	favorite BOOLEAN NOT NULL DEFAULT FALSE CHECK (favorite IN (0, 1)),
	UNIQUE (radio_id, name)
);

-- stations and podcasts; ids start at 1000 (1-999 are own streams, kept in memory)
CREATE TABLE items (
	id          INTEGER PRIMARY KEY AUTOINCREMENT CHECK (id >= 1000),
	radio_id    INTEGER NOT NULL REFERENCES radios (id) ON DELETE CASCADE,
	kind        TEXT    NOT NULL CHECK (kind IN ('station', 'podcast')),
	name        TEXT    NOT NULL,
	description TEXT    NOT NULL DEFAULT '',
	logo        TEXT    NOT NULL DEFAULT '',
	url         TEXT    NOT NULL,
	type        TEXT    NOT NULL CHECK (type IN ('rss', 'nc', 'radio')),
	final_url   BOOLEAN NOT NULL DEFAULT FALSE CHECK (final_url IN (0, 1)),
	proxy       BOOLEAN NOT NULL DEFAULT FALSE CHECK (proxy IN (0, 1)),
	category_id INTEGER REFERENCES categories (id) ON DELETE SET NULL
);
INSERT INTO sqlite_sequence (name, seq) VALUES ('items', 999);

-- podcast episode URLs already finished, keyed by the radio whose content is served (its merge target, or itself)
CREATE TABLE finished_episodes (
	radio_id INTEGER NOT NULL REFERENCES radios (id) ON DELETE CASCADE,
	url      TEXT    NOT NULL,
	PRIMARY KEY (radio_id, url)
);

-- recently played streams: a local item, or a Radio-Browser station (name and url are looked up)
CREATE TABLE last_streams (
	radio_id     INTEGER NOT NULL REFERENCES radios (id) ON DELETE CASCADE,
	item_id      INTEGER REFERENCES items (id) ON DELETE CASCADE,
	browser_uuid TEXT    REFERENCES radio_browser_known (uuid) ON DELETE CASCADE,
	played_at    INTEGER NOT NULL,
	CHECK ((item_id IS NULL) <> (browser_uuid IS NULL)),
	UNIQUE (radio_id, item_id),
	UNIQUE (radio_id, browser_uuid)
);

-- Radio-Browser stations, refetched when fetched_at is older than CACHE_EXPIRE
CREATE TABLE radio_browser_known (
	uuid        TEXT    PRIMARY KEY CHECK (length(uuid) = 32),
	name        TEXT    NOT NULL,
	url         TEXT    NOT NULL,
	logo        TEXT    NOT NULL DEFAULT '',
	description TEXT    NOT NULL DEFAULT '',
	fetched_at  INTEGER NOT NULL
);
`,
	// 2: when a radio last called the Radio-API (Unix seconds), so that unclaimed radios without content
	// can be removed; radios that exist count as seen now
	`
ALTER TABLE radios ADD COLUMN last_seen INTEGER NOT NULL DEFAULT 0;
UPDATE radios SET last_seen = CAST(strftime('%s', 'now') AS INTEGER);
`,
	// 3: indexes for the lists of a radio, and for the foreign keys: without one, SQLite reads the whole child
	// table for each row it deletes, and for each station when radio_browser_known is trimmed
	`
CREATE INDEX items_radio ON items (radio_id);
CREATE INDEX items_category ON items (category_id);
CREATE INDEX last_streams_item ON last_streams (item_id);
CREATE INDEX last_streams_browser ON last_streams (browser_uuid);
CREATE INDEX radio_merges_target ON radio_merges (target_radio_id);
CREATE INDEX radios_user ON radios (user_id);
CREATE INDEX tokens_user ON tokens (user_id);
`,
	// 4: the ID of a deleted radio is not used again (AUTOINCREMENT, which only a new table can get): the app keeps
	// state of a radio in memory by its ID, such as the episode it started, and a new radio must not take it over
	`
CREATE TABLE radios_new (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	-- the account that manages this radio; NULL if unclaimed, deleting the account deletes the radio
	user_id   INTEGER REFERENCES users (id) ON DELETE CASCADE,
	mac       TEXT UNIQUE,
	-- RID as sent by JSON radios in the login headers
	r_id      TEXT UNIQUE,
	code      TEXT NOT NULL UNIQUE,
	-- secret of the utility routes (streams, logos): random when the radio is created, renewed on unclaim;
	-- never part of the JSON dump
	radio_token TEXT NOT NULL UNIQUE,
	-- the last call of the Radio-API (Unix seconds)
	last_seen INTEGER NOT NULL DEFAULT 0
);
INSERT INTO radios_new (id, user_id, mac, r_id, code, radio_token, last_seen)
	SELECT id, user_id, mac, r_id, code, radio_token, last_seen FROM radios;
DROP TABLE radios;
ALTER TABLE radios_new RENAME TO radios;
CREATE INDEX radios_user ON radios (user_id);
`,
	// 5: the networks a radio may call the Radio-API from, in the format of ALLOWED_DOMAIN; NULL for all that
	// ALLOWED_DOMAIN allows
	`
ALTER TABLE radios ADD COLUMN allowed_domain TEXT;
`,
}

// currentSchema is the schema version this build of the app expects.
var currentSchema = len(migrations)

// minDumpSchema is the oldest schema version whose dump can be imported: the migrations after it change nothing
// that is in a dump, or add a value that may be missing (allowed_domain of a radio). Raise it with a migration that
// changes more.
const minDumpSchema = 2
