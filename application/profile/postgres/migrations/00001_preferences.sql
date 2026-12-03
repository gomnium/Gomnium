CREATE TABLE public.gomnium_app_user_preferences (
 user_id uuid PRIMARY KEY REFERENCES public.gomnium_auth_users(id) ON DELETE CASCADE,
 language text NOT NULL DEFAULT '' CHECK (octet_length(language) <= 128),
 date_format text NOT NULL DEFAULT 'locale' CHECK (date_format IN ('locale','dd.MM.yyyy','yyyy-MM-dd','dd/MM/yyyy','MM/dd/yyyy'))
);
