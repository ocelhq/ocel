use std::collections::HashSet;

use anyhow::Result;
use async_trait::async_trait;
use casbin::function_map::{OperatorFunction, dynamic_to_str};
use casbin::{CoreApi, DefaultModel, Enforcer, MemoryAdapter, MgmtApi};
use chrono::{DateTime, Utc};
use tokio::sync::RwLock;

use crate::authz::{Authz, DOC_ACTIONS, Kind, Thing, Who};
use crate::store::{Row, Store};

/// All the rules live in this process's memory.
pub struct Casbin {
    store: Store,
    enforcer: RwLock<Enforcer>,
}

#[derive(PartialEq, Eq, Hash)]
struct Rule {
    kind: &'static str, // p, g or g2
    args: Vec<String>,
}

/// Every row of the app, as rules.
fn rules_of(row: &Row) -> Vec<Rule> {
    let within = |kind, what: String, of: String| Rule { kind, args: vec![what, of] };
    let rules = |who: &str, thing: &str, why: &str, until: &str, effect: &str, actions: &[&str]| -> Vec<Rule> {
        let rule =
            |action: &&str| Rule { kind: "p", args: [who, thing, action, why, until, effect].map(String::from).into() };
        actions.iter().map(rule).collect()
    };
    let allow = |who: &str, thing: &str, why, actions: &[&str]| rules(who, thing, why, "", "allow", actions);
    let deny = |who: &str, thing: &str, why, actions: &[&str]| rules(who, thing, why, "", "deny", actions);

    match row {
        Row::Person(row) => {
            let (person, company) = (format!("person:{}", row.id), &row.company_id);
            let mut all = vec![
                within("g", person.clone(), format!("{}:{company}", row.role)),
                within("g", person, format!("everyone:{company}")),
            ];
            let everything = [&DOC_ACTIONS[..], &["add", "manage"]].concat();
            all.extend(allow(&format!("admin:{company}"), &format!("company:{company}"), "admin", &everything));
            all
        }
        Row::TeamMember(row) => {
            vec![within("g", format!("person:{}", row.person_id), format!("team:{}", row.team_id))]
        }
        Row::Folder(row) => {
            let folder = format!("folder:{}", row.id);
            let parent = match &row.parent_id {
                Some(parent) => format!("folder:{parent}"),
                None => format!("company:{}", row.company_id),
            };
            let owner = format!("person:{}", row.owner_id);
            let mut all = allow(&owner, &folder, "owner", &["view", "edit", "share", "add"]);
            all.push(within("g2", folder, parent));
            all
        }
        Row::Doc(row) => {
            let (doc, author) = (format!("doc:{}", row.id), format!("person:{}", row.author_id));
            let mut all = allow(&author, &doc, "author", &["view", "edit", "delete", "share"]);
            all.extend(deny(&author, &doc, "author", &["publish"]));
            if row.status == "published" {
                all.extend(allow(&format!("member:{}", row.company_id), &doc, "published", &["view"]));
            }
            if row.locked {
                all.extend(deny(&format!("everyone:{}", row.company_id), &doc, "locked", &["edit", "delete"]));
            }
            all.push(within("g2", doc, format!("folder:{}", row.folder_id)));
            all
        }
        Row::Comment(row) => {
            let comment = format!("comment:{}", row.id);
            let mut all = allow(&format!("person:{}", row.author_id), &comment, "author", &["edit"]);
            all.push(within("g2", comment, format!("doc:{}", row.doc_id)));
            all
        }
        Row::Share(row) => {
            let until = row.expires_at.map(|end| end.to_rfc3339()).unwrap_or_default();
            let actions: &[&str] = if row.role == "editor" { &["view", "edit", "add"] } else { &["view"] };
            rules(&row.who, &row.thing, "share", &until, "allow", actions)
        }
        Row::Role(row) => {
            let actions: Vec<&str> = row.actions.iter().map(String::as_str).collect();
            allow(&format!("role:{}", row.id), &format!("company:{}", row.company_id), "role", &actions)
        }
        Row::RoleMember(row) => {
            vec![within("g", format!("person:{}", row.person_id), format!("role:{}", row.role_id))]
        }
    }
}

fn not_ended(until: &str) -> bool {
    until.is_empty() || DateTime::parse_from_rfc3339(until).is_ok_and(|end| end > Utc::now())
}

async fn empty() -> Result<Enforcer> {
    let model = DefaultModel::from_file("../policies/casbin/model.conf").await?;
    let mut enforcer = Enforcer::new(model, MemoryAdapter::default()).await?;
    enforcer.add_function("notEnded", OperatorFunction::Arg1(|until| not_ended(&dynamic_to_str(&until)).into()));
    Ok(enforcer)
}

impl Casbin {
    pub async fn new(store: Store) -> Result<Self> {
        Ok(Casbin { store, enforcer: RwLock::new(empty().await?) })
    }
}

#[async_trait]
impl Authz for Casbin {
    async fn start(&self) -> Result<()> {
        *self.enforcer.write().await = empty().await?;
        for row in self.store.everything().await? {
            self.changed(None, Some(&row)).await?;
        }
        Ok(())
    }

    async fn changed(&self, before: Option<&Row>, after: Option<&Row>) -> Result<()> {
        let old: HashSet<Rule> = before.map(rules_of).into_iter().flatten().collect();
        let new: HashSet<Rule> = after.map(rules_of).into_iter().flatten().collect();
        let mut enforcer = self.enforcer.write().await;
        for rule in old.difference(&new) {
            match rule.kind {
                "p" => enforcer.remove_policy(rule.args.clone()).await?,
                kind => enforcer.remove_named_grouping_policy(kind, rule.args.clone()).await?,
            };
        }
        for rule in new.difference(&old) {
            match rule.kind {
                "p" => enforcer.add_policy(rule.args.clone()).await?,
                kind => enforcer.add_named_grouping_policy(kind, rule.args.clone()).await?,
            };
        }
        Ok(())
    }

    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        // Deleting a comment takes its author, or anyone who can edit the doc it's in.
        let asked = if thing.kind == Kind::Comment { "edit" } else { action };
        let enforcer = self.enforcer.read().await;
        Ok(who.agent_can(action) && enforcer.enforce((format!("person:{}", who.id), thing.to_string(), asked))?)
    }

    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>> {
        let mut allowed = vec![];
        for action in DOC_ACTIONS {
            if self.can(who, action, &Thing::doc(doc)).await? {
                allowed.push(action.into());
            }
        }
        Ok(allowed)
    }

    /// There is no "what can they see?", so this checks every doc in the company.
    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        let mut docs = vec![];
        for doc in self.store.company_docs(&who.id).await? {
            if self.can(who, "view", &Thing::doc(&doc.id)).await? {
                docs.push(doc.id);
            }
        }
        Ok(docs)
    }

    async fn people(&self, doc: &str) -> Result<Vec<String>> {
        let mut people = vec![];
        for id in self.store.colleagues(doc).await? {
            if self.can(&Who::person(&id), "view", &Thing::doc(doc)).await? {
                people.push(id);
            }
        }
        Ok(people)
    }
}
