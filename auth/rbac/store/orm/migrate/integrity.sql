-- Auth owns this referenced UUID. Apply Auth history before RBAC; sharing a pool
-- does not merge the two generated graphs. Deletion requires explicit revocation.
ALTER TABLE "public"."gomnium_rbac_user_roles" ADD CONSTRAINT "gomnium_rbac_assignment_user_fkey" FOREIGN KEY ("user_id") REFERENCES "public"."gomnium_auth_users" ("id") ON DELETE RESTRICT;
-- Database-owned synchronization row, never created at runtime or package import.
INSERT INTO "public"."gomnium_rbac_policy" ("id", "management_key") VALUES (1, '');
