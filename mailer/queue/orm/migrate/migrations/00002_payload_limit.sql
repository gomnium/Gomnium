-- Widen only the payload CHECK. Existing queue rows and all other constraints
-- remain intact; apply through the existing transactional Atlas runner.
ALTER TABLE "public"."gomnium_mailer_jobs"
  DROP CONSTRAINT "gomnium_mailer_payload_bound",
  ADD CONSTRAINT "gomnium_mailer_payload_bound" CHECK (octet_length(payload) <= 47185920);
