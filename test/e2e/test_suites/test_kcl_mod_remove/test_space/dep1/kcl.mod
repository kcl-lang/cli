[package]
name = "dep1"
edition = "v0.7.0"
version = "0.0.1"

[dependencies]
dep2 = { path = "../dep2", version = "0.0.1" }
