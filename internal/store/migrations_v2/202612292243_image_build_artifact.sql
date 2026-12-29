-- What an image build makes: a container image, or a TestFlight upload
-- of an iOS app (a catalogue entry's artifact). Fixed at insert: the
-- scheduler copies it from the entry, and the build Task's template is
-- chosen by it. The constant default fills the rows already there and
-- the inserts of a pod older than this migration, which builds only
-- images, without rewriting the table. The ALTER TABLE takes an ACCESS
-- EXCLUSIVE lock on image_builds: lock_timeout bounds the stall behind a
-- long transaction, past which this migration fails and the pod retries
-- it on its next start.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE image_builds ADD COLUMN artifact text NOT NULL DEFAULT 'image'
    CHECK (artifact IN ('image', 'testflight'));
