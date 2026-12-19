//! Кеш компактных блоков в памяти: для синка через lightwalletd.

use std::collections::BTreeMap;
use std::sync::Mutex;

use async_trait::async_trait;
use zcash_client_backend::data_api::chain::{BlockCache, BlockSource, error};
use zcash_client_backend::data_api::scanning::ScanRange;
use zcash_client_backend::proto::compact_formats::CompactBlock;
use zcash_protocol::consensus::BlockHeight;

#[derive(Debug)]
pub struct CacheError(String);
impl std::fmt::Display for CacheError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.0)
    }
}
impl std::error::Error for CacheError {}

#[derive(Default)]
pub struct MemCache(Mutex<BTreeMap<u64, CompactBlock>>);

impl MemCache {
    fn lock(&self) -> Result<std::sync::MutexGuard<'_, BTreeMap<u64, CompactBlock>>, CacheError> {
        self.0
            .lock()
            .map_err(|_| CacheError("кеш блоков отравлен".into()))
    }
}

impl BlockSource for MemCache {
    type Error = CacheError;
    fn with_blocks<F, WalletErrT>(
        &self,
        from: Option<BlockHeight>,
        limit: Option<usize>,
        mut with_block: F,
    ) -> Result<(), error::Error<WalletErrT, Self::Error>>
    where
        F: FnMut(CompactBlock) -> Result<(), error::Error<WalletErrT, Self::Error>>,
    {
        let blocks: Vec<CompactBlock> = {
            let g = self.lock().map_err(error::Error::BlockSource)?;
            let start = from.map(u64::from).unwrap_or(0);
            g.range(start..)
                .take(limit.unwrap_or(usize::MAX))
                .map(|(_, b)| b.clone())
                .collect()
        };
        for b in blocks {
            with_block(b)?;
        }
        Ok(())
    }
}

#[async_trait]
impl BlockCache for MemCache {
    fn get_tip_height(
        &self,
        range: Option<&ScanRange>,
    ) -> Result<Option<BlockHeight>, Self::Error> {
        let g = self.lock()?;
        let tip = match range {
            Some(r) => g
                .range(u64::from(r.block_range().start)..u64::from(r.block_range().end))
                .next_back()
                .map(|(h, _)| *h),
            None => g.keys().next_back().copied(),
        };
        Ok(tip.map(|h| BlockHeight::from_u32(h as u32)))
    }

    async fn read(&self, range: &ScanRange) -> Result<Vec<CompactBlock>, Self::Error> {
        let g = self.lock()?;
        Ok(
            g.range(u64::from(range.block_range().start)..u64::from(range.block_range().end))
                .map(|(_, b)| b.clone())
                .collect(),
        )
    }

    async fn insert(&self, blocks: Vec<CompactBlock>) -> Result<(), Self::Error> {
        let mut g = self.lock()?;
        for b in blocks {
            g.insert(b.height, b);
        }
        Ok(())
    }

    async fn delete(&self, range: ScanRange) -> Result<(), Self::Error> {
        let mut g = self.lock()?;
        g.retain(|h, _| {
            !range
                .block_range()
                .contains(&BlockHeight::from_u32(*h as u32))
        });
        Ok(())
    }
}
