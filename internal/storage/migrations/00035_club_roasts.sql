-- +goose Up
CREATE TABLE roast_settings(chat_id INTEGER PRIMARY KEY REFERENCES chats(chat_id), days INTEGER NOT NULL CHECK(days BETWEEN 0 AND 127), clock TEXT NOT NULL, effective INTEGER NOT NULL);
CREATE TABLE roast_posts(id INTEGER PRIMARY KEY, chat_id INTEGER NOT NULL REFERENCES roast_settings(chat_id), format TEXT NOT NULL, body TEXT NOT NULL, provider TEXT NOT NULL, policy TEXT NOT NULL, created_at INTEGER NOT NULL, day TEXT, state TEXT NOT NULL DEFAULT 'ready' CHECK(state IN ('ready','sending','sent','retry','unknown','failed')), retry_at INTEGER NOT NULL DEFAULT 0, message_id INTEGER, sent_at INTEGER, UNIQUE(chat_id,body), UNIQUE(chat_id,day), UNIQUE(chat_id,message_id));
CREATE INDEX roast_stock ON roast_posts(chat_id,state,id);
CREATE TABLE roast_reactions(update_id INTEGER PRIMARY KEY,post_id INTEGER NOT NULL REFERENCES roast_posts(id),occurred_at INTEGER NOT NULL,received_at INTEGER NOT NULL,mode TEXT NOT NULL,before_json TEXT NOT NULL,after_json TEXT NOT NULL);
CREATE TABLE ai_work_new (
 id INTEGER PRIMARY KEY,
 kind TEXT NOT NULL CHECK(kind IN ('fact_refill','meme_refill','feature_title','club_reminder_refill','film_research','roast_refill')),
 scope_id INTEGER NOT NULL,
 work_key TEXT NOT NULL UNIQUE,
 state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','running','waiting','done')),
 priority INTEGER NOT NULL DEFAULT 0,
 next_attempt INTEGER NOT NULL DEFAULT 0,
 claimed_until INTEGER NOT NULL DEFAULT 0,
 attempts INTEGER NOT NULL DEFAULT 0,
 last_error_code TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL,
 updated_at INTEGER NOT NULL
);
INSERT INTO ai_work_new SELECT * FROM ai_work;
DROP TABLE ai_work;
ALTER TABLE ai_work_new RENAME TO ai_work;
CREATE INDEX ai_work_due ON ai_work(state,next_attempt,priority DESC,id);
CREATE INDEX ai_work_scope ON ai_work(kind,scope_id);
-- +goose Down
DROP TABLE roast_reactions;
DROP TABLE roast_posts;
DROP TABLE roast_settings;
DELETE FROM ai_work WHERE kind='roast_refill';
CREATE TABLE ai_work_new (
 id INTEGER PRIMARY KEY,
 kind TEXT NOT NULL CHECK(kind IN ('fact_refill','meme_refill','feature_title','club_reminder_refill','film_research')),
 scope_id INTEGER NOT NULL,
 work_key TEXT NOT NULL UNIQUE,
 state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','running','waiting','done')),
 priority INTEGER NOT NULL DEFAULT 0,
 next_attempt INTEGER NOT NULL DEFAULT 0,
 claimed_until INTEGER NOT NULL DEFAULT 0,
 attempts INTEGER NOT NULL DEFAULT 0,
 last_error_code TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL,
 updated_at INTEGER NOT NULL
);
INSERT INTO ai_work_new SELECT * FROM ai_work;
DROP TABLE ai_work;
ALTER TABLE ai_work_new RENAME TO ai_work;
CREATE INDEX ai_work_due ON ai_work(state,next_attempt,priority DESC,id);
CREATE INDEX ai_work_scope ON ai_work(kind,scope_id);
