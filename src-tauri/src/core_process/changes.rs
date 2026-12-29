//! Installing an update and replacing the process must never overlap.
//! Only the reservation travels across an await, never the mutex guard.
use std::sync::{Arc, Mutex};

use super::{CODE_START_FAILED, CODE_UPDATE_FAILED, CoreError};

#[derive(Clone, Copy, PartialEq)]
enum Operation {
    Replace,
    Install,
}

#[derive(Clone, Default)]
pub(crate) struct CoreChanges {
    active: Arc<Mutex<Option<Operation>>>,
}

pub(crate) struct Reservation(Option<CoreChanges>);

impl CoreChanges {
    pub(super) fn replace(&self) -> Result<Reservation, CoreError> {
        self.reserve(Operation::Replace)
    }

    pub(crate) fn install(&self) -> Result<Reservation, CoreError> {
        self.reserve(Operation::Install)
    }

    pub(super) fn check_start(&self) -> Result<(), CoreError> {
        if *self.active.lock().unwrap() == Some(Operation::Install) {
            return Err(installing());
        }
        Ok(())
    }

    fn reserve(&self, operation: Operation) -> Result<Reservation, CoreError> {
        let mut active = self.active.lock().unwrap();
        match *active {
            Some(Operation::Install) => return Err(installing()),
            Some(Operation::Replace) => {
                let code = match operation {
                    Operation::Replace => CODE_START_FAILED,
                    Operation::Install => CODE_UPDATE_FAILED,
                };
                return Err(CoreError::local(code, "the core is being replaced"));
            }
            None => *active = Some(operation),
        }
        Ok(Reservation(Some(self.clone())))
    }
}

fn installing() -> CoreError {
    CoreError::local(CODE_UPDATE_FAILED, "already installing an update")
}

impl Reservation {
    pub(crate) fn keep_until_exit(mut self) {
        self.0 = None;
    }
}

impl Drop for Reservation {
    fn drop(&mut self) {
        if let Some(changes) = &self.0 {
            *changes.active.lock().unwrap() = None;
        }
    }
}
