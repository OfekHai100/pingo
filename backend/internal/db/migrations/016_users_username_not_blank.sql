-- Remove any users whose trimmed username is blank.  These rows cannot have
-- been created through the normal registration flow (which trims and rejects
-- empty input) and represent invalid data from out-of-band imports or direct
-- database manipulation.  ON DELETE CASCADE on all referencing tables ensures
-- their dependent rows are cleaned up automatically.
DELETE FROM users WHERE btrim(username) = '';

-- Enforce the invariant at the database level so no future import, admin
-- script, direct INSERT, or maintenance path can insert a blank username.
ALTER TABLE users
    ADD CONSTRAINT users_username_not_blank CHECK (btrim(username) <> '');
