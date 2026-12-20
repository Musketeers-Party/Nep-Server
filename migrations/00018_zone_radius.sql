-- +goose Up
ALTER TABLE nep.zones
    DROP CONSTRAINT zones_radius_m_check,
    ADD CONSTRAINT zones_radius_m_check CHECK (radius_m > 0 AND radius_m <= 500000);

-- +goose Down
-- Refuse rollback if a zone exceeds the old limit; never shrink existing zones.
ALTER TABLE nep.zones
    DROP CONSTRAINT zones_radius_m_check,
    ADD CONSTRAINT zones_radius_m_check CHECK (radius_m > 0 AND radius_m <= 5000);
