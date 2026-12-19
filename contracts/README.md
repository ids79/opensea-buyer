# ArbitrageExecutor

Deploy with `owner = BUYER_ADDRESS`.

The contract executes the OpenSea-generated BUY call, grants the SELL conduit
approval to the NFT contract, then executes the OpenSea-generated SELL call.
Every operation is one EVM transaction. Any revert rolls back the BUY and the
approval as well.

For native-ETH listings, fund the executor with the ETH needed for the BUY in
the same transaction. For WETH listings, the executor must already hold the
required WETH and the WETH approval for the BUY conduit must be configured
separately; this starter does not hide ERC20 funding/approval behind the
atomic operation.
