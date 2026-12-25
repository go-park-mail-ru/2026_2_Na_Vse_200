DROP TRIGGER invalidate_email ON account;
DROP FUNCTION invalidate_email();
DROP TABLE email_token;
ALTER TABLE account DROP COLUMN email_verified_at;
