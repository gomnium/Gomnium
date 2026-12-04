CREATE TABLE public.gomnium_navigation_drawers (
    owner text PRIMARY KEY,
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    icon text NOT NULL CHECK (length(icon) <= 256),
    position integer NOT NULL CHECK (position >= 0)
);
