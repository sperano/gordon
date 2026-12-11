-- A project's optional display colour, chosen from the web theme's named
-- palette. Existing projects stay uncoloured.
ALTER TABLE project_settings
    ADD COLUMN color text CHECK (color IN ('violet', 'teal', 'orange', 'pink', 'blue', 'green'));
