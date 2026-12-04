CREATE TABLE public.gomnium_frontend_routes (
 application text NOT NULL,
 id text NOT NULL,
 component text NOT NULL,
 title text NOT NULL,
 path text NOT NULL UNIQUE,
 grant_key text NOT NULL UNIQUE,
 builtin boolean NOT NULL,
 PRIMARY KEY (application,id)
);
