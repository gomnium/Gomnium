ALTER TABLE public.gomnium_app_navigation
 DROP CONSTRAINT gomnium_app_navigation_title_check,
 DROP CONSTRAINT gomnium_app_navigation_target_check,
 ADD COLUMN owner text NOT NULL DEFAULT '',
 ADD COLUMN kind text NOT NULL DEFAULT 'link',
 ADD COLUMN icon text NOT NULL DEFAULT '',
 ADD COLUMN title_key text NOT NULL DEFAULT '',
 ADD COLUMN parent_id uuid,
 ADD CONSTRAINT navigation_shape CHECK (
   kind IN ('link','group','heading','divider') AND length(title)<=120 AND
   (kind='divider' OR length(title)>0) AND length(target)<=256 AND
   (kind!='link' OR target!='') AND (kind IN ('link','group') OR target='')),
 ADD UNIQUE (id,owner),
 ADD FOREIGN KEY (parent_id,owner) REFERENCES public.gomnium_app_navigation(id,owner);
UPDATE public.gomnium_app_navigation SET owner=split_part(target,'/',1);
CREATE TABLE public.gomnium_navigation_seeds (page text PRIMARY KEY);
