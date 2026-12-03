CREATE TABLE public.gomnium_auth_admin_policy (
 singleton boolean PRIMARY KEY CHECK (singleton),
 inactive_days integer NOT NULL DEFAULT 0 CHECK (inactive_days BETWEEN 0 AND 3650),
 protected_account uuid REFERENCES public.gomnium_auth_users(id) ON DELETE RESTRICT,
 CHECK (inactive_days = 0 OR protected_account IS NOT NULL)
);
INSERT INTO public.gomnium_auth_admin_policy (singleton) VALUES (true);
CREATE TABLE public.gomnium_auth_admin_activity (
 user_id uuid PRIMARY KEY REFERENCES public.gomnium_auth_users(id) ON DELETE CASCADE,
 reenabled_at timestamptz,
 refreshed_at timestamptz
);
CREATE FUNCTION public.gomnium_auth_admin_reenabled() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO public.gomnium_auth_admin_activity (user_id,reenabled_at) VALUES (NEW.id,statement_timestamp())
 ON CONFLICT (user_id) DO UPDATE SET reenabled_at=EXCLUDED.reenabled_at;
 RETURN NEW;
END $$;
CREATE TRIGGER gomnium_auth_admin_reenabled AFTER UPDATE OF status ON public.gomnium_auth_users
 FOR EACH ROW WHEN (OLD.status='disabled' AND NEW.status='enabled') EXECUTE FUNCTION public.gomnium_auth_admin_reenabled();
