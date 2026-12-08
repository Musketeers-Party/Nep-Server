-- +goose Up
CREATE SCHEMA nep;
REVOKE ALL ON SCHEMA nep FROM PUBLIC;

CREATE TABLE nep.accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username text UNIQUE NOT NULL,
    password_hash text NOT NULL
);

CREATE TABLE nep.zones (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text UNIQUE NOT NULL,
    latitude double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    radius_m double precision NOT NULL CHECK (radius_m > 0 AND radius_m <= 5000),
    active boolean NOT NULL DEFAULT true
);

-- +goose StatementBegin
CREATE FUNCTION nep.distance_m(lat1 double precision, lon1 double precision,
                               lat2 double precision, lon2 double precision)
RETURNS double precision LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT 12742000 * asin(sqrt(least(1.0,
        power(sin(radians(lat2 - lat1) / 2), 2) +
        cos(radians(lat1)) * cos(radians(lat2)) *
        power(sin(radians(lon2 - lon1) / 2), 2))));
$$;
-- +goose StatementEnd
REVOKE EXECUTE ON FUNCTION nep.distance_m(double precision, double precision, double precision, double precision) FROM PUBLIC;

CREATE TABLE nep.gems (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    author_id uuid,
    request_id uuid,
    zone_id uuid NOT NULL REFERENCES nep.zones(id),
    latitude double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    category text NOT NULL CHECK (category IN ('scenery', 'food', 'story', 'other')),
    message text NOT NULL CHECK (char_length(message) BETWEEN 1 AND 280),
    created_at timestamptz NOT NULL,
    original_expiry timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    hidden_at timestamptz,
    UNIQUE (author_id, request_id),
    CHECK ((author_id IS NULL) = (request_id IS NULL))
);
CREATE INDEX gems_visible_expiry ON nep.gems (expires_at) WHERE hidden_at IS NULL;

CREATE TABLE nep.unlocks (
    gem_id uuid NOT NULL REFERENCES nep.gems(id) ON DELETE CASCADE,
    user_id uuid NOT NULL,
    PRIMARY KEY (gem_id, user_id)
);

CREATE TABLE nep.ratings (
    gem_id uuid NOT NULL,
    user_id uuid NOT NULL,
    choice text NOT NULL CHECK (choice IN ('good', 'trap')),
    resulting_expiry timestamptz NOT NULL,
    PRIMARY KEY (gem_id, user_id),
    FOREIGN KEY (gem_id, user_id) REFERENCES nep.unlocks(gem_id, user_id) ON DELETE CASCADE
);

CREATE TABLE nep.reports (
    gem_id uuid NOT NULL,
    user_id uuid NOT NULL,
    reason text NOT NULL CHECK (reason IN ('unsafe', 'spam', 'abuse', 'other')),
    reported_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (gem_id, user_id),
    FOREIGN KEY (gem_id, user_id) REFERENCES nep.unlocks(gem_id, user_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE nep.reports, nep.ratings, nep.unlocks, nep.gems, nep.zones, nep.accounts;
DROP FUNCTION nep.distance_m(double precision, double precision, double precision, double precision);
DROP SCHEMA nep;
