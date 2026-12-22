// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;
 
interface IERC20 {
    function balanceOf(address account) external view returns (uint256);
    function approve(address spender, uint256 amount) external returns (bool);
    function transfer(address to, uint256 amount) external returns (bool);
    function transferFrom(address from, address to, uint256 amount) external returns (bool);
}
 
interface IERC721 {
    function approve(address to, uint256 tokenId) external;
    function setApprovalForAll(address operator, bool approved) external;
    function safeTransferFrom(address from, address to, uint256 tokenId) external;
}
 
interface IERC1155 {
    function setApprovalForAll(address operator, bool approved) external;
    function safeTransferFrom(address from, address to, uint256 id, uint256 amount, bytes calldata data) external;
}

interface IWETH {
    function withdraw(uint256 wad) external;
}
 
/**
 * Atomic BUY -> optional approvals -> SELL executor.
 *
 * The owner submits one Ethereum transaction. If any call reverts, the whole
 * transaction reverts, including the preceding Seaport purchase.
 *
 * The contract intentionally has no generic public arbitrary-call method.
 * Only the owner can invoke executeAtomic, and the caller supplies the two
 * OpenSea-generated Seaport calldata blobs and the exact token approval needed
 * by the SELL leg.
 */
contract ArbitrageExecutor {
    error NotOwner();
    error ZeroAddress();
    error CallFailed(uint8 leg, bytes reason);
    error NativeValueMismatch();
    error UnsupportedApprovalType();
    error NotAContract(address target);
    error BuilderTipFailed();
 
    address public immutable owner;
    address public immutable weth;

    // Minimum WETH balance _payoutWETH requires before sweeping; below it,
    // proceeds accumulate on the contract instead of being swept after every
    // single trade. Defaults to 0, which sweeps on any nonzero balance.
    uint256 public amountForWithdrawal;

    // When true, _payoutWETH unwraps the balance to native ETH before sending
    // it to the owner, instead of transferring WETH directly.
    bool public payoutAsEth;
 
    struct Call {
        address target;
        uint256 value;
        bytes data;
    }
 
    struct Funding {
        address token;
        uint256 amount;
        address spender;
    }
 
    struct Approval {
        uint8 itemType; // 2 = ERC721, 3 = ERC1155
        address token;
        address operator;
        uint256 identifier; // ERC721 tokenId; ignored for ERC1155
    }
 
    event AtomicExecution(bytes32 indexed operationId, address indexed owner);
    // token = address(0) means native ETH.
    event Swept(address indexed token, uint256 amount, address indexed to);
    event BuilderTipPaid(address indexed builder, uint256 amount);
    event SweptNFT(address indexed token, uint256 identifier, uint256 amount, address indexed to);
 
    constructor(address owner_, address weth_) {
        if (owner_ == address(0)) revert ZeroAddress();
        if (weth_.code.length == 0) revert NotAContract(weth_);
        owner = owner_;
        weth = weth_;
    }
 
    modifier onlyOwner() {
        if (msg.sender != owner) revert NotOwner();
        _;
    }
 
    receive() external payable {}
 
    // Seaport's ERC721 path uses a raw transferFrom and does not need this hook,
    // but it is kept for defense in depth against future/alternate transfer paths.
    function onERC721Received(address, address, uint256, bytes calldata) external pure returns (bytes4) {
        return this.onERC721Received.selector;
    }
 
    // ERC1155's safeTransferFrom/safeBatchTransferFrom revert unless the recipient
    // implements these hooks, so they are required for any ERC1155 buy leg to succeed.
    function onERC1155Received(address, address, uint256, uint256, bytes calldata) external pure returns (bytes4) {
        return this.onERC1155Received.selector;
    }
 
    function onERC1155BatchReceived(address, address, uint256[] calldata, uint256[] calldata, bytes calldata)
        external
        pure
        returns (bytes4)
    {
        return this.onERC1155BatchReceived.selector;
    }
 
    function executeAtomic(
        bytes32 operationId,
        Call calldata buy,
        Funding calldata funding,
        Approval calldata approval,
        Call calldata sell,
        uint256 builderTip
    ) external payable onlyOwner {
        // The executor receives exactly the native value needed by the two legs and the tip.
        uint256 required = buy.value + sell.value + builderTip;
        if (msg.value != required) revert NativeValueMismatch();
 
        if (funding.amount != 0) {
            if (funding.token == address(0) || funding.spender == address(0)) revert ZeroAddress();
            require(IERC20(funding.token).transferFrom(owner, address(this), funding.amount), "ERC20_FUND_FAILED");
            // Reset to zero first: some tokens (e.g. USDT) revert on a non-zero -> non-zero approve.
            require(IERC20(funding.token).approve(funding.spender, 0), "ERC20_APPROVE_RESET_FAILED");
            require(IERC20(funding.token).approve(funding.spender, funding.amount), "ERC20_APPROVE_FAILED");
        }
 
        _execute(1, buy);
 
        // If SELL or the ERC1155 approval revocation fails, the whole transaction
        // reverts, including BUY and the approval changes. ERC721 token approval
        // is cleared by the token transfer; ERC1155 operator approval is revoked below.
        if (approval.itemType == 2) {
            IERC721(approval.token).approve(approval.operator, approval.identifier);
        } else if (approval.itemType == 3) {
            IERC1155(approval.token).setApprovalForAll(approval.operator, true);
        } else {
            revert UnsupportedApprovalType();
        }
 
        _execute(2, sell);
 
        if (approval.itemType == 3) {
            IERC1155(approval.token).setApprovalForAll(approval.operator, false);
        }
 
        // Tip is paid first: it is a fixed amount escrowed via msg.value, unlike
        // _payoutWETH's ETH-mode sweep, which takes the contract's *entire*
        // native balance and would otherwise take the tip's share too.
        _payBuilderTip(builderTip);
        _payoutWETH();
 
        emit AtomicExecution(operationId, msg.sender);
    }
 
    // Pays the block's fee recipient. Reached only after both legs succeeded, so a
    // failed trade never pays the tip.
    function _payBuilderTip(uint256 amount) private {
        if (amount == 0) return;
        (bool ok,) = block.coinbase.call{value: amount}("");
        if (!ok) revert BuilderTipFailed();
        emit BuilderTipPaid(block.coinbase, amount);
    }
 
    // Sends the contract's entire WETH balance to the owner: sale proceeds,
    // unspent funding and any WETH left here earlier.
    function _payoutWETH() private {
        uint256 amount = IERC20(weth).balanceOf(address(this));
        if (amount == 0 || amount < amountForWithdrawal) return;

        if (payoutAsEth) {
            IWETH(weth).withdraw(amount);
            amount = address(this).balance;
            (bool ok,) = owner.call{value: amount}("");
            require(ok, "ETH_PAYOUT_FAILED");
            emit Swept(address(0), amount, owner);
        } else {
            require(IERC20(weth).transfer(owner, amount), "WETH_PAYOUT_FAILED");
            emit Swept(weth, amount, owner);
        }
    }

    function setAmountForWithdrawal(uint256 amount, bool payoutAsEth_) external onlyOwner {
        amountForWithdrawal = amount;
        payoutAsEth = payoutAsEth_;
    }
 
    function _execute(uint8 leg, Call calldata c) private {
        // A low-level call to an address without code succeeds and keeps the ETH.
        if (c.target.code.length == 0) revert NotAContract(c.target);
        (bool ok, bytes memory ret) = c.target.call{value: c.value}(c.data);
        if (!ok) revert CallFailed(leg, ret);
    }
 
    // Grants a standing ERC20 approval (e.g. WETH to the OpenSea conduit), the
    // same one-time setup OpenSea's own UI does for human sellers/bidders.
    // Seaport's single-order fulfillment (no match) pays every consideration
    // item — fee, royalty, whatever — out of the fulfiller's own balance, but
    // it processes the order's own offer transfer first in the same call, so
    // this allowance is all that's needed; the spender (conduit) picks each
    // transfer's recipient itself; approving it once covers any number of them.
    function approveToken(address token, address spender, uint256 amount) external onlyOwner {
        if (token == address(0) || spender == address(0)) revert ZeroAddress();
        // Reset to zero first: some tokens (e.g. USDT) revert on a non-zero -> non-zero approve.
        require(IERC20(token).approve(spender, 0), "ERC20_APPROVE_RESET_FAILED");
        require(IERC20(token).approve(spender, amount), "ERC20_APPROVE_FAILED");
    }

    function sweepETH(address payable to) external onlyOwner {
        if (to == address(0)) revert ZeroAddress();
        uint256 amount = address(this).balance;
        to.transfer(amount);
        emit Swept(address(0), amount, to);
    }
 
    function sweepERC20(address token, address to, uint256 amount) external onlyOwner {
        if (to == address(0)) revert ZeroAddress();
        require(IERC20(token).transfer(to, amount), "ERC20_TRANSFER_FAILED");
        emit Swept(token, amount, to);
    }
 
    // Recovers an ERC721 token stuck on the contract (e.g. direct/accidental transfer
    // outside of executeAtomic), since the contract has no other way to move it out.
    function sweepERC721(address token, address to, uint256 identifier) external onlyOwner {
        if (to == address(0)) revert ZeroAddress();
        IERC721(token).safeTransferFrom(address(this), to, identifier);
        emit SweptNFT(token, identifier, 1, to);
    }
 
    function sweepERC1155(address token, address to, uint256 identifier, uint256 amount) external onlyOwner {
        if (to == address(0)) revert ZeroAddress();
        IERC1155(token).safeTransferFrom(address(this), to, identifier, amount, "");
        emit SweptNFT(token, identifier, amount, to);
    }
}