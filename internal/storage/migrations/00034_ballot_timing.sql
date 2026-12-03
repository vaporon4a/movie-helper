-- +goose Up
ALTER TABLE club_public_ballots ADD COLUMN first_delay_s INTEGER CHECK (first_delay_s >= 0);
-- Existing ballots have no reliable receipt time.
ALTER TABLE club_public_ballots ADD COLUMN timing_lost INTEGER NOT NULL DEFAULT 1 CHECK (timing_lost IN (0,1));
CREATE INDEX club_untimed_polls ON club_public_ballots(poll_id) WHERE timing_lost=1;

-- +goose Down
DROP INDEX club_untimed_polls;
ALTER TABLE club_public_ballots DROP COLUMN timing_lost;
ALTER TABLE club_public_ballots DROP COLUMN first_delay_s;
