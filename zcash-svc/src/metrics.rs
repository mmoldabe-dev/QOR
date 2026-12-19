use prometheus::{IntCounterVec, IntGauge, Opts, Registry};

pub struct Metrics {
    pub registry: Registry,
    pub sync_height: IntGauge,
    pub chain_tip_height: IntGauge,
    pub grpc_requests: IntCounterVec,
    pub broadcasts: IntCounterVec,
    pub events: IntCounterVec,
    pub sync_errors: prometheus::IntCounter,
}

impl Metrics {
    pub fn new() -> Result<Self, prometheus::Error> {
        let registry = Registry::new();
        let sync_height = IntGauge::new(
            "zcash_sync_height",
            "Высота, до которой просканирован кошелёк",
        )?;
        let chain_tip_height =
            IntGauge::new("zcash_chain_tip_height", "Вершина цепочки по lightwalletd")?;
        let grpc_requests = IntCounterVec::new(
            Opts::new(
                "zcash_grpc_requests_total",
                "Запросы gRPC по методу и коду ответа",
            ),
            &["method", "code"],
        )?;
        let broadcasts = IntCounterVec::new(
            Opts::new("zcash_broadcast_total", "Отправки транзакций в сеть"),
            &["result"],
        )?;
        let events = IntCounterVec::new(
            Opts::new("zcash_events_total", "Новые события по виду"),
            &["kind"],
        )?;
        let sync_errors = prometheus::IntCounter::new(
            "zcash_sync_errors_total",
            "Неудачные циклы синхронизации",
        )?;
        registry.register(Box::new(sync_height.clone()))?;
        registry.register(Box::new(chain_tip_height.clone()))?;
        registry.register(Box::new(grpc_requests.clone()))?;
        registry.register(Box::new(broadcasts.clone()))?;
        registry.register(Box::new(events.clone()))?;
        registry.register(Box::new(sync_errors.clone()))?;
        Ok(Self {
            registry,
            sync_height,
            chain_tip_height,
            grpc_requests,
            broadcasts,
            events,
            sync_errors,
        })
    }

    pub fn render(&self) -> String {
        let mut out = String::new();
        let _ = prometheus::TextEncoder::new().encode_utf8(&self.registry.gather(), &mut out);
        out
    }
}
