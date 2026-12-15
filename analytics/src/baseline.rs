//! Prior-only, calendar-window statistics for one path at a time.
use crate::{median, median_absolute_deviation};
use serde::Serialize;
use std::collections::VecDeque;
use time::{Date, Duration, OffsetDateTime, UtcOffset, format_description::well_known::Rfc3339};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum SeasonalMode {
    None,
    DayOfWeek,
    HourOfDay,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Granularity {
    Daily,
    Hourly,
}

#[derive(Debug, Clone, Copy, Serialize)]
pub struct BaselineConfig {
    pub window_days: u32,
    pub minimum_points: usize,
    pub alpha: f64,
    pub lower_quantile: f64,
    pub upper_quantile: f64,
    pub seasonal: SeasonalMode,
    pub minimum_seasonal_points: usize,
    pub recovery_days: usize,
    pub recovery_absolute_tolerance_ms: f64,
    pub recovery_relative_tolerance: f64,
}

impl Default for BaselineConfig {
    fn default() -> Self {
        Self {
            window_days: 14,
            minimum_points: 5,
            alpha: 0.3,
            lower_quantile: 0.1,
            upper_quantile: 0.9,
            seasonal: SeasonalMode::DayOfWeek,
            minimum_seasonal_points: 5,
            recovery_days: 3,
            recovery_absolute_tolerance_ms: 10.0,
            recovery_relative_tolerance: 0.2,
        }
    }
}

impl BaselineConfig {
    pub fn validate(self) -> Result<Self, &'static str> {
        if self.window_days == 0
            || self.minimum_points == 0
            || self.minimum_seasonal_points == 0
            || self.recovery_days == 0
            || !self.alpha.is_finite()
            || self.alpha <= 0.0
            || self.alpha > 1.0
            || !self.lower_quantile.is_finite()
            || !self.upper_quantile.is_finite()
            || self.lower_quantile < 0.0
            || self.upper_quantile > 1.0
            || self.lower_quantile >= self.upper_quantile
            || !self.recovery_absolute_tolerance_ms.is_finite()
            || self.recovery_absolute_tolerance_ms < 0.0
            || !self.recovery_relative_tolerance.is_finite()
            || self.recovery_relative_tolerance < 0.0
        {
            return Err("invalid baseline configuration");
        }
        Ok(self)
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct BaselineStats {
    pub as_of_utc: String,
    pub first_observation_utc: String,
    pub last_observation_utc: String,
    pub points: usize,
    pub source_samples: u64,
    pub median_ms: f64,
    pub mad_ms: f64,
    pub ewma_mean_ms: f64,
    pub ewma_variance_ms2: f64,
    pub lower_band_ms: f64,
    pub upper_band_ms: f64,
    pub selection: SeasonalMode,
    pub fallback_reason: Option<&'static str>,
}

#[derive(Clone)]
struct Point {
    at: OffsetDateTime,
    value: f64,
    samples: u64,
}

pub struct Baseline {
    config: BaselineConfig,
    history: VecDeque<Point>,
    frozen: Option<OffsetDateTime>,
    last: Option<OffsetDateTime>,
    recovery_count: usize,
    granularity: Option<Granularity>,
}

pub fn daily_timestamp(value: &str) -> Option<OffsetDateTime> {
    let date = if value.len() == 10 {
        let mut parts = value.split('-');
        let year = parts.next()?.parse().ok()?;
        let month = parts.next()?.parse::<u8>().ok()?.try_into().ok()?;
        let day = parts.next()?.parse().ok()?;
        if parts.next().is_some() {
            return None;
        }
        Date::from_calendar_date(year, month, day).ok()?
    } else {
        OffsetDateTime::parse(value, &Rfc3339)
            .ok()?
            .to_offset(UtcOffset::UTC)
            .date()
    };
    Some(date.midnight().assume_utc())
}

fn timestamp(value: OffsetDateTime) -> String {
    value
        .to_offset(UtcOffset::UTC)
        .format(&Rfc3339)
        .expect("UTC timestamp")
}

fn quantile(sorted: &[f64], q: f64) -> f64 {
    let index = q * (sorted.len() - 1) as f64;
    let low = index.floor() as usize;
    let high = index.ceil() as usize;
    sorted[low] + (sorted[high] - sorted[low]) * (index - low as f64)
}

impl Baseline {
    pub fn new(config: BaselineConfig) -> Result<Self, &'static str> {
        Ok(Self {
            config: config.validate()?,
            history: VecDeque::new(),
            frozen: None,
            last: None,
            recovery_count: 0,
            granularity: None,
        })
    }

    pub fn is_frozen(&self) -> bool {
        self.frozen.is_some()
    }

    /// Select prior points in the calendar window. A frozen incident keeps its original baseline.
    pub fn snapshot(&self, at: OffsetDateTime, granularity: Granularity) -> Option<BaselineStats> {
        if self.granularity.is_some_and(|g| g != granularity)
            || self.last.is_some_and(|last| at <= last)
        {
            return None;
        }
        let at = at.to_offset(UtcOffset::UTC);
        let anchor = self.frozen.unwrap_or(at);
        let start = anchor.checked_sub(Duration::days(i64::from(self.config.window_days)))?;
        let all: Vec<_> = self
            .history
            .iter()
            .filter(|p| p.at >= start && p.at < anchor)
            .collect();
        if all.len() < self.config.minimum_points {
            return None;
        }
        let mut selection = SeasonalMode::None;
        let mut fallback_reason = None;
        let matching: Vec<_> = match self.config.seasonal {
            SeasonalMode::None => Vec::new(),
            SeasonalMode::DayOfWeek => all
                .iter()
                .copied()
                .filter(|p| p.at.weekday() == at.weekday())
                .collect(),
            SeasonalMode::HourOfDay if granularity == Granularity::Hourly => all
                .iter()
                .copied()
                .filter(|p| p.at.hour() == at.hour())
                .collect(),
            SeasonalMode::HourOfDay => {
                fallback_reason = Some("hour_of_day_requires_hourly_data");
                Vec::new()
            }
        };
        if self.config.seasonal != SeasonalMode::None && fallback_reason.is_none() {
            if matching.len()
                >= self
                    .config
                    .minimum_seasonal_points
                    .max(self.config.minimum_points)
            {
                selection = self.config.seasonal;
            } else {
                fallback_reason = Some("insufficient_seasonal_history");
            }
        }
        let points = if selection == SeasonalMode::None {
            all
        } else {
            matching
        };
        let values: Vec<_> = points.iter().map(|p| p.value).collect();
        let mut sorted = values.clone();
        sorted.sort_by(f64::total_cmp);
        // Normalized exponentially decaying weights, newest observation weighted most.
        let (mut weight, mut mean, mut m2) = (0.0, 0.0, 0.0);
        for value in &values {
            weight = weight * (1.0 - self.config.alpha) + 1.0;
            let delta = value - mean;
            mean += delta / weight;
            m2 = m2 * (1.0 - self.config.alpha) + delta * (value - mean);
        }
        Some(BaselineStats {
            as_of_utc: timestamp(anchor),
            first_observation_utc: timestamp(points.first()?.at),
            last_observation_utc: timestamp(points.last()?.at),
            points: points.len(),
            source_samples: points
                .iter()
                .fold(0u64, |sum, p| sum.saturating_add(p.samples)),
            median_ms: median(&values)?,
            mad_ms: median_absolute_deviation(&values)?,
            ewma_mean_ms: mean,
            ewma_variance_ms2: (m2 / weight).max(0.0),
            lower_band_ms: quantile(&sorted, self.config.lower_quantile),
            upper_band_ms: quantile(&sorted, self.config.upper_quantile),
            selection,
            fallback_reason,
        })
    }

    /// Record observations in strictly increasing UTC order. Missing values interrupt recovery.
    /// Candidates freeze the supplied prior snapshot until consecutive in-tolerance observations.
    pub fn record(
        &mut self,
        at: OffsetDateTime,
        granularity: Granularity,
        value: Option<f64>,
        samples: u64,
        candidate: bool,
        prior: Option<&BaselineStats>,
    ) -> Result<(), &'static str> {
        let at = at.to_offset(UtcOffset::UTC);
        if self.last.is_some_and(|last| at <= last)
            || (granularity == Granularity::Daily
                && self.last.is_some_and(|last| at.date() == last.date()))
            || self.granularity.is_some_and(|g| g != granularity)
        {
            return Err(
                "baseline observations must have increasing timestamps and consistent granularity",
            );
        }
        let consecutive = self.last.is_some_and(|last| match granularity {
            Granularity::Daily => at.date() == last.date().next_day().unwrap_or(last.date()),
            Granularity::Hourly => at - last == Duration::hours(1),
        });
        self.last = Some(at);
        self.granularity = Some(granularity);
        let value = value.filter(|v| v.is_finite() && *v >= 0.0 && samples > 0);
        if self.frozen.is_none() && candidate && prior.is_some() {
            self.frozen = Some(at);
            self.recovery_count = 0;
            return Ok(());
        }
        if self.frozen.is_some() {
            let Some(frozen) = prior else {
                self.recovery_count = 0;
                return Ok(());
            };
            let tolerance = self
                .config
                .recovery_absolute_tolerance_ms
                .max(frozen.median_ms * self.config.recovery_relative_tolerance);
            if !candidate && value.is_some_and(|v| (v - frozen.median_ms).abs() <= tolerance) {
                self.recovery_count = if consecutive {
                    self.recovery_count + 1
                } else {
                    1
                };
            } else {
                self.recovery_count = 0;
            }
            let required = match granularity {
                Granularity::Daily => self.config.recovery_days,
                Granularity::Hourly => self.config.recovery_days.saturating_mul(24),
            };
            if self.recovery_count < required {
                return Ok(());
            }
            self.frozen = None;
            self.recovery_count = 0;
        }
        let cutoff = at.checked_sub(Duration::days(i64::from(self.config.window_days)));
        while self
            .history
            .front()
            .is_some_and(|p| cutoff.is_some_and(|c| p.at < c))
        {
            self.history.pop_front();
        }
        if let Some(value) = value {
            self.history.push_back(Point { at, value, samples });
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use time::Month;

    fn start() -> OffsetDateTime {
        Date::from_calendar_date(2026, Month::January, 1)
            .unwrap()
            .midnight()
            .assume_utc()
    }

    fn config() -> BaselineConfig {
        BaselineConfig {
            window_days: 30,
            minimum_points: 2,
            seasonal: SeasonalMode::None,
            ..BaselineConfig::default()
        }
    }

    fn record(b: &mut Baseline, at: OffsetDateTime, value: Option<f64>, candidate: bool) {
        let prior = b.snapshot(at, Granularity::Daily);
        b.record(at, Granularity::Daily, value, 10, candidate, prior.as_ref())
            .unwrap();
    }

    #[test]
    fn calendar_windows_expire_even_when_measurements_are_missing() {
        for days in [7, 14, 30, 60, 90, 11] {
            let mut b = Baseline::new(BaselineConfig {
                window_days: days,
                ..config()
            })
            .unwrap();
            record(&mut b, start(), Some(10.0), false);
            record(&mut b, start() + Duration::days(1), Some(20.0), false);
            let boundary = start() + Duration::days(i64::from(days));
            assert_eq!(b.snapshot(boundary, Granularity::Daily).unwrap().points, 2);
            assert!(
                b.snapshot(boundary + Duration::days(1), Granularity::Daily)
                    .is_none()
            );
        }
    }

    #[test]
    fn weighted_statistics_and_interpolated_bands_use_only_prior_values() {
        let mut b = Baseline::new(BaselineConfig {
            alpha: 0.5,
            lower_quantile: 0.25,
            upper_quantile: 0.75,
            ..config()
        })
        .unwrap();
        record(&mut b, start(), Some(10.0), false);
        record(&mut b, start() + Duration::days(1), Some(20.0), false);
        let s = b
            .snapshot(start() + Duration::days(2), Granularity::Daily)
            .unwrap();
        assert_eq!(s.median_ms, 15.0);
        assert_eq!((s.lower_band_ms, s.upper_band_ms), (12.5, 17.5));
        assert!((s.ewma_mean_ms - 50.0 / 3.0).abs() < 1e-9);
        assert!((s.ewma_variance_ms2 - 200.0 / 9.0).abs() < 1e-9);
        assert_eq!(s.source_samples, 20);
    }

    #[test]
    fn seasonal_selection_requires_matching_history_and_real_granularity() {
        let mut weekly = Baseline::new(BaselineConfig {
            window_days: 30,
            seasonal: SeasonalMode::DayOfWeek,
            minimum_seasonal_points: 3,
            ..config()
        })
        .unwrap();
        for day in 0..15 {
            record(
                &mut weekly,
                start() + Duration::days(day),
                Some(if day % 7 == 0 { 50.0 } else { 10.0 }),
                false,
            );
        }
        let s = weekly
            .snapshot(start() + Duration::days(21), Granularity::Daily)
            .unwrap();
        assert_eq!(s.selection, SeasonalMode::DayOfWeek);
        assert_eq!((s.points, s.median_ms), (3, 50.0));
        let fallback = weekly
            .snapshot(start() + Duration::days(20), Granularity::Daily)
            .unwrap();
        assert_eq!(
            fallback.fallback_reason,
            Some("insufficient_seasonal_history")
        );

        let mut daily = Baseline::new(BaselineConfig {
            seasonal: SeasonalMode::HourOfDay,
            ..config()
        })
        .unwrap();
        for day in 0..2 {
            record(&mut daily, start() + Duration::days(day), Some(10.0), false);
        }
        assert_eq!(
            daily
                .snapshot(start() + Duration::days(2), Granularity::Daily)
                .unwrap()
                .fallback_reason,
            Some("hour_of_day_requires_hourly_data")
        );
        assert!(
            daily
                .snapshot(start() + Duration::days(2), Granularity::Hourly)
                .is_none()
        );

        let mut hourly = Baseline::new(BaselineConfig {
            seasonal: SeasonalMode::HourOfDay,
            minimum_seasonal_points: 2,
            ..config()
        })
        .unwrap();
        for hour in 0..48 {
            hourly
                .record(
                    start() + Duration::hours(hour),
                    Granularity::Hourly,
                    Some(if hour % 24 == 0 { 50.0 } else { 10.0 }),
                    1,
                    false,
                    None,
                )
                .unwrap();
        }
        let s = hourly
            .snapshot(start() + Duration::hours(48), Granularity::Hourly)
            .unwrap();
        assert_eq!(
            (s.selection, s.points, s.median_ms),
            (SeasonalMode::HourOfDay, 2, 50.0)
        );
    }

    #[test]
    fn incidents_freeze_history_until_consecutive_recovery_days() {
        let mut b = Baseline::new(BaselineConfig {
            window_days: 7,
            recovery_days: 3,
            ..config()
        })
        .unwrap();
        for day in 0..5 {
            record(&mut b, start() + Duration::days(day), Some(40.0), false);
        }
        record(&mut b, start() + Duration::days(5), Some(100.0), true);
        for day in 6..20 {
            record(&mut b, start() + Duration::days(day), Some(55.0), false);
        }
        assert!(b.is_frozen());
        let s = b
            .snapshot(start() + Duration::days(20), Granularity::Daily)
            .unwrap();
        assert_eq!((s.points, s.median_ms), (5, 40.0));
        record(&mut b, start() + Duration::days(20), Some(42.0), false);
        record(&mut b, start() + Duration::days(21), None, false);
        for day in 22..24 {
            record(&mut b, start() + Duration::days(day), Some(42.0), false);
        }
        assert!(b.is_frozen());
        record(&mut b, start() + Duration::days(24), Some(42.0), false);
        assert!(!b.is_frozen());
        assert!(
            b.snapshot(start() + Duration::days(25), Granularity::Daily)
                .is_none()
        );
    }

    #[test]
    fn frozen_history_still_selects_the_current_weekday() {
        let mut b = Baseline::new(BaselineConfig {
            window_days: 30,
            seasonal: SeasonalMode::DayOfWeek,
            minimum_seasonal_points: 2,
            ..config()
        })
        .unwrap();
        for day in 0..21 {
            record(
                &mut b,
                start() + Duration::days(day),
                Some(10.0 + (day % 7) as f64),
                false,
            );
        }
        record(&mut b, start() + Duration::days(21), Some(100.0), true);
        let s = b
            .snapshot(start() + Duration::days(22), Granularity::Daily)
            .unwrap();
        assert!(b.is_frozen());
        assert_eq!((s.selection, s.median_ms), (SeasonalMode::DayOfWeek, 11.0));
        assert_eq!(s.as_of_utc, timestamp(start() + Duration::days(21)));
    }

    #[test]
    fn invalid_configs_and_duplicate_or_mixed_observations_are_rejected() {
        for cfg in [
            BaselineConfig {
                alpha: 0.0,
                ..config()
            },
            BaselineConfig {
                lower_quantile: f64::NAN,
                ..config()
            },
            BaselineConfig {
                window_days: 0,
                ..config()
            },
            BaselineConfig {
                lower_quantile: 0.9,
                upper_quantile: 0.1,
                ..config()
            },
        ] {
            assert!(Baseline::new(cfg).is_err());
        }
        let mut b = Baseline::new(config()).unwrap();
        record(&mut b, start(), Some(10.0), false);
        assert!(
            b.record(start(), Granularity::Daily, Some(10.0), 1, false, None)
                .is_err()
        );
        assert!(
            b.record(
                start() + Duration::hours(1),
                Granularity::Hourly,
                Some(10.0),
                1,
                false,
                None
            )
            .is_err()
        );
        assert!(daily_timestamp("2026-02-30").is_none());
        assert_eq!(daily_timestamp("2026-01-02T01:00:00+02:00"), Some(start()));
    }
}
