ALTER TABLE public.gomnium_auth_admin_policy ADD COLUMN has_override boolean NOT NULL DEFAULT false;
UPDATE public.gomnium_auth_admin_policy SET has_override=true WHERE inactive_days>0;
