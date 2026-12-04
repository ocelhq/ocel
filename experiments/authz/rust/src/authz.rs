use std::fmt;

use anyhow::Result;
use async_trait::async_trait;

use crate::store::Row;

pub const DOC_ACTIONS: [&str; 6] = ["view", "edit", "delete", "publish", "share", "lock"];

/// A person, or an agent acting for them that may only do what `only` lists.
pub struct Who {
    pub id: String,
    pub only: Option<Vec<String>>,
}

impl Who {
    pub fn person(id: &str) -> Self {
        Who { id: id.into(), only: None }
    }

    pub fn agent_can(&self, action: &str) -> bool {
        self.only.as_ref().is_none_or(|only| only.iter().any(|one| one == action))
    }
}

#[derive(Clone, Copy, PartialEq)]
pub enum Kind {
    Doc,
    Folder,
    Comment,
    Company,
}

pub struct Thing {
    pub kind: Kind,
    pub id: String,
}

impl Thing {
    pub fn new(kind: Kind, id: &str) -> Self {
        Thing { kind, id: id.into() }
    }

    pub fn doc(id: &str) -> Self {
        Thing::new(Kind::Doc, id)
    }
}

impl fmt::Display for Kind {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(match self {
            Kind::Doc => "doc",
            Kind::Folder => "folder",
            Kind::Comment => "comment",
            Kind::Company => "company",
        })
    }
}

impl fmt::Display for Thing {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        write!(f, "{}:{}", self.kind, self.id)
    }
}

/// Everything the app asks of an authorization tool. One file in tools/ per tool.
#[async_trait]
pub trait Authz: Send + Sync {
    /// The app has started, or its data was reset.
    async fn start(&self) -> Result<()> {
        Ok(())
    }

    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool>;

    /// Which buttons to show on a doc.
    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>>;

    /// The docs someone can see.
    async fn docs(&self, who: &Who) -> Result<Vec<String>>;

    /// The people who can see a doc.
    async fn people(&self, doc: &str) -> Result<Vec<String>>;

    /// The app changed a row. Only tools that keep their own copy of the data need to know.
    async fn changed(&self, _before: Option<&Row>, _after: Option<&Row>) -> Result<()> {
        Ok(())
    }
}
