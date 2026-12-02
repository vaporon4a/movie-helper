-- +goose Up
CREATE TABLE club_public_ballots (
 poll_id INTEGER NOT NULL REFERENCES club_profile_polls(id),
 user_id INTEGER NOT NULL,
 update_id INTEGER NOT NULL,
 choices TEXT NOT NULL,
 PRIMARY KEY(poll_id,user_id)
);
CREATE TABLE club_digest_names (
 chat_id INTEGER NOT NULL REFERENCES chats(chat_id),
 user_id INTEGER NOT NULL,
 display_name TEXT NOT NULL,
 PRIMARY KEY(chat_id,user_id)
);
DELETE FROM club_slot_roles;
UPDATE club_profile_polls SET state='cancelled', error_code='genre_retired'
 WHERE topic='genre' AND state='planned';
-- +goose Down
DROP TABLE club_digest_names;
DROP TABLE club_public_ballots;
DELETE FROM club_slot_roles;
