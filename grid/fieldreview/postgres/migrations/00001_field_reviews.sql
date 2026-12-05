CREATE TABLE public.gomnium_field_reviews (
    role_id uuid NOT NULL REFERENCES public.gomnium_rbac_roles(id) ON DELETE CASCADE,
    grid_id text NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    rules jsonb NOT NULL,
    PRIMARY KEY (role_id, grid_id)
);
