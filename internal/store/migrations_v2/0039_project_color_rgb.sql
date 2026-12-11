-- A project's colour may also be an RGB colour, a lowercase #rrggbb as
-- an HTML colour input gives it (settings.ValidColor). The named colours
-- stay valid, so every stored row passes the new check.
ALTER TABLE project_settings DROP CONSTRAINT project_settings_color_check;
ALTER TABLE project_settings ADD CONSTRAINT project_settings_color_check
    CHECK (color IN ('violet', 'teal', 'orange', 'pink', 'blue', 'green') OR color ~ '^#[0-9a-f]{6}$');
