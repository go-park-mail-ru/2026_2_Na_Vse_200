ALTER TABLE account ADD COLUMN email_verified_at timestamptz;
CREATE TABLE email_token (
 account_id uuid REFERENCES account(id) ON DELETE CASCADE,
 purpose text NOT NULL,
 email text NOT NULL,
 digest bytea UNIQUE NOT NULL,
 issued timestamptz NOT NULL DEFAULT now(),
 expires timestamptz NOT NULL,
 PRIMARY KEY(account_id,purpose)
);
CREATE FUNCTION invalidate_email() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.email IS DISTINCT FROM OLD.email THEN
   NEW.email_verified_at := NULL;
   DELETE FROM email_token WHERE account_id=OLD.id;
 ELSIF NEW.password_hash IS DISTINCT FROM OLD.password_hash THEN
   DELETE FROM email_token WHERE account_id=OLD.id AND purpose='reset';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER invalidate_email BEFORE UPDATE OF email,password_hash ON account
FOR EACH ROW EXECUTE FUNCTION invalidate_email();
DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'music_api') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON public.email_token TO music_api;
        GRANT UPDATE (email_verified_at) ON public.account TO music_api;
    END IF;
END $$;
