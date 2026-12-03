CREATE TABLE public.gomnium_app_navigation (
 id uuid PRIMARY KEY,
 title text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
 target text NOT NULL CHECK (length(target) BETWEEN 3 AND 256),
 permission text NOT NULL DEFAULT '',
 position integer NOT NULL DEFAULT 0
);
