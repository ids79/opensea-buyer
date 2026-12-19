// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import {ArbitrageExecutor} from "../contracts/ArbitrageExecutor.sol";

// Minimal cheatcode interface (selector-compatible with forge-std's Vm) so the
// suite has no external dependency (the repo has no git/forge-std installed).
interface IVm {
    function prank(address) external;
    function deal(address, uint256) external;
    function expectRevert() external;
    function expectRevert(bytes4) external;
    function expectRevert(bytes calldata) external;
}

address constant VM_ADDRESS = address(uint160(uint256(keccak256("hevm cheat code"))));

interface IERC1155ReceiverLike {
    function onERC1155Received(address, address, uint256, uint256, bytes calldata) external returns (bytes4);
}

// ---- Test-only token mocks --------------------------------------------------

contract MockERC721 {
    mapping(uint256 => address) public ownerOf;
    mapping(uint256 => address) public getApproved;
    mapping(address => mapping(address => bool)) public isApprovedForAll;

    function mint(address to, uint256 tokenId) external {
        ownerOf[tokenId] = to;
    }

    function approve(address to, uint256 tokenId) external {
        require(msg.sender == ownerOf[tokenId], "MockERC721: not owner");
        getApproved[tokenId] = to;
    }

    function setApprovalForAll(address operator, bool approved) external {
        isApprovedForAll[msg.sender][operator] = approved;
    }

    function transferFrom(address from, address to, uint256 tokenId) external {
        _transfer(from, to, tokenId);
    }

    function safeTransferFrom(address from, address to, uint256 tokenId) external {
        _transfer(from, to, tokenId);
    }

    function _transfer(address from, address to, uint256 tokenId) internal {
        require(ownerOf[tokenId] == from, "MockERC721: wrong from");
        require(
            msg.sender == from || msg.sender == getApproved[tokenId] || isApprovedForAll[from][msg.sender],
            "MockERC721: not authorized"
        );
        ownerOf[tokenId] = to;
        getApproved[tokenId] = address(0);
    }
}

contract MockERC1155 {
    mapping(uint256 => mapping(address => uint256)) public balanceOf;
    mapping(address => mapping(address => bool)) public isApprovedForAll;

    function mint(address to, uint256 id, uint256 amount) external {
        balanceOf[id][to] += amount;
    }

    function setApprovalForAll(address operator, bool approved) external {
        isApprovedForAll[msg.sender][operator] = approved;
    }

    // Faithfully enforces EIP-1155: reverts if `to` is a contract that does not
    // implement/accept onERC1155Received. This is what exposed the original bug.
    function safeTransferFrom(address from, address to, uint256 id, uint256 amount, bytes calldata data) external {
        require(msg.sender == from || isApprovedForAll[from][msg.sender], "MockERC1155: not authorized");
        require(balanceOf[id][from] >= amount, "MockERC1155: insufficient balance");

        balanceOf[id][from] -= amount;
        balanceOf[id][to] += amount;

        if (to.code.length > 0) {
            bytes4 ret = IERC1155ReceiverLike(to).onERC1155Received(msg.sender, from, id, amount, data);
            require(ret == IERC1155ReceiverLike.onERC1155Received.selector, "MockERC1155: receiver rejected");
        }
    }
}

contract MockERC20 {
    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;

    function mint(address to, uint256 amount) external {
        balanceOf[to] += amount;
    }

    function approve(address spender, uint256 amount) external returns (bool) {
        allowance[msg.sender][spender] = amount;
        return true;
    }

    function transfer(address to, uint256 amount) external returns (bool) {
        balanceOf[msg.sender] -= amount;
        balanceOf[to] += amount;
        return true;
    }

    function transferFrom(address from, address to, uint256 amount) external returns (bool) {
        allowance[from][msg.sender] -= amount;
        balanceOf[from] -= amount;
        balanceOf[to] += amount;
        return true;
    }

    // Minimal WETH9-style unwrap: burns the caller's balance and sends back
    // real ETH, which this mock must already hold (tests fund it via vm.deal).
    function withdraw(uint256 amount) external {
        balanceOf[msg.sender] -= amount;
        (bool ok,) = msg.sender.call{value: amount}("");
        require(ok, "MockERC20: withdraw transfer failed");
    }

    receive() external payable {}
}

// Rejects a direct non-zero -> non-zero approve change, like USDT. Used to prove
// the executor resets allowance to zero before setting a new value.
contract StrictERC20 {
    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;

    function mint(address to, uint256 amount) external {
        balanceOf[to] += amount;
    }

    function approve(address spender, uint256 amount) external returns (bool) {
        uint256 current = allowance[msg.sender][spender];
        require(current == 0 || amount == 0, "StrictERC20: unsafe approve");
        allowance[msg.sender][spender] = amount;
        return true;
    }

    function transfer(address to, uint256 amount) external returns (bool) {
        balanceOf[msg.sender] -= amount;
        balanceOf[to] += amount;
        return true;
    }

    function transferFrom(address from, address to, uint256 amount) external returns (bool) {
        allowance[from][msg.sender] -= amount;
        balanceOf[from] -= amount;
        balanceOf[to] += amount;
        return true;
    }
}

// ---- Test-only "marketplace" mocks standing in for Seaport ------------------

contract MockBuy721 {
    function fulfill(MockERC721 nft, address to, uint256 tokenId) external payable {
        nft.transferFrom(address(this), to, tokenId);
    }
}

contract MockSell721 {
    function fulfill(MockERC721 nft, address from, uint256 tokenId) external payable {
        nft.transferFrom(from, address(this), tokenId);
    }
}

contract MockBuy1155 {
    function fulfill(MockERC1155 nft, address to, uint256 id, uint256 amount) external payable {
        nft.safeTransferFrom(address(this), to, id, amount, "");
    }
}

contract MockSell1155 {
    function fulfill(MockERC1155 nft, address from, address to, uint256 id, uint256 amount) external payable {
        nft.safeTransferFrom(from, to, id, amount, "");
    }
}

contract RevertingTarget {
    function boom() external payable {
        revert("RevertingTarget: boom");
    }
}

// A deployed no-op target: _execute() now requires buy.target/sell.target to have
// code, so a bare placeholder address no longer works for "should succeed" legs.
contract NoopTarget {
    receive() external payable {}
    fallback() external payable {}
}

// ---- Tests -------------------------------------------------------------------

contract ArbitrageExecutorTest {
    IVm constant vm = IVm(VM_ADDRESS);

    ArbitrageExecutor executor;
    MockERC20 wethToken;
    address notOwner = address(0xBAD);
    address buyer = address(0xBEEF);
    // approve()/setApprovalForAll() are typed interface calls, so Solidity inserts an
    // extcodesize check on the target regardless of the no-code-target guard added to
    // _execute(); a bare address only works here where the approval step is never reached.
    address constant NOOP_TARGET = address(0x9999);

    // This contract is the executor's owner (see setUp), so it must be able to
    // receive the native ETH _payoutWETH forwards when payoutAsEth is enabled.
    receive() external payable {}

    function setUp() public {
        wethToken = new MockERC20();
        executor = new ArbitrageExecutor(address(this), address(wethToken));
        vm.deal(address(this), 1_000 ether);
    }

    // _execute() now requires buy.target/sell.target to have code (NotAContract otherwise),
    // so this deploys a real no-op contract rather than pointing at a bare address.
    function _emptyCall() internal returns (ArbitrageExecutor.Call memory) {
        return ArbitrageExecutor.Call({target: address(new NoopTarget()), value: 0, data: ""});
    }

    function _emptyFunding() internal pure returns (ArbitrageExecutor.Funding memory) {
        return ArbitrageExecutor.Funding({token: address(0), amount: 0, spender: address(0)});
    }

    function _execLowLevel(
        bytes32 operationId,
        ArbitrageExecutor.Call memory buy,
        ArbitrageExecutor.Funding memory funding,
        ArbitrageExecutor.Approval memory approval,
        ArbitrageExecutor.Call memory sell,
        uint256 value
    ) internal returns (bool ok, bytes memory ret) {
        (ok, ret) = _execLowLevel(operationId, buy, funding, approval, sell, value, 0);
    }

    function _execLowLevel(
        bytes32 operationId,
        ArbitrageExecutor.Call memory buy,
        ArbitrageExecutor.Funding memory funding,
        ArbitrageExecutor.Approval memory approval,
        ArbitrageExecutor.Call memory sell,
        uint256 value,
        uint256 builderTip
    ) internal returns (bool ok, bytes memory ret) {
        (ok, ret) = address(executor).call{value: value}(
            abi.encodeCall(ArbitrageExecutor.executeAtomic, (operationId, buy, funding, approval, sell, builderTip))
        );
    }

    function _stripSelector(bytes memory data) internal pure returns (bytes memory out) {
        out = new bytes(data.length - 4);
        for (uint256 i = 4; i < data.length; i++) {
            out[i - 4] = data[i];
        }
    }

    // A real (mock) ERC721 whose approve() the executor can call trivially-successfully,
    // for tests where the approval leg's outcome is irrelevant. Approval.token is called
    // through a typed interface (IERC721(token).approve(...)), so Solidity inserts an
    // extcodesize check — a plain no-code address reverts there, even on a real chain.
    function _dummyApproval() internal returns (ArbitrageExecutor.Approval memory) {
        MockERC721 nft = new MockERC721();
        nft.mint(address(executor), 0);
        return ArbitrageExecutor.Approval({itemType: 2, token: address(nft), operator: address(0), identifier: 0});
    }

    // --- access control ---

    // NB: `_emptyCall()` deploys a NoopTarget via `new`, which is itself a CALL/CREATE
    // frame. vm.expectRevert() only guards the very next call, so every argument with
    // side effects must be evaluated into a local *before* expectRevert()/prank(), not
    // inline inside the executeAtomic(...) call.
    function test_RevertsIfNotOwner() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();

        vm.prank(notOwner);
        vm.expectRevert(ArbitrageExecutor.NotOwner.selector);
        executor.executeAtomic(
            bytes32(0),
            buyLeg,
            _emptyFunding(),
            ArbitrageExecutor.Approval({itemType: 2, token: address(0), operator: address(0), identifier: 0}),
            sellLeg,
            0
        );
    }

    // --- value accounting ---

    function test_RevertsOnNativeValueMismatch() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();

        vm.expectRevert(ArbitrageExecutor.NativeValueMismatch.selector);
        executor.executeAtomic{value: 1 wei}(
            bytes32(0),
            buyLeg,
            _emptyFunding(),
            ArbitrageExecutor.Approval({itemType: 2, token: address(0), operator: address(0), identifier: 0}),
            sellLeg,
            0
        );
    }

    // --- approval type validation ---

    function test_RevertsOnUnsupportedApprovalType() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall(); // succeeds trivially (real no-op contract)
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();

        vm.expectRevert(ArbitrageExecutor.UnsupportedApprovalType.selector);
        executor.executeAtomic(
            bytes32(0),
            buyLeg,
            _emptyFunding(),
            ArbitrageExecutor.Approval({itemType: 1, token: address(0), operator: address(0), identifier: 0}),
            sellLeg,
            0
        );
    }

    // --- call failure propagation ---

    function test_RevertsOnBuyLegFailure() public {
        RevertingTarget bad = new RevertingTarget();

        (bool ok, bytes memory ret) = _execLowLevel(
            bytes32(0),
            ArbitrageExecutor.Call({target: address(bad), value: 0, data: abi.encodeCall(RevertingTarget.boom, ())}),
            _emptyFunding(),
            ArbitrageExecutor.Approval({itemType: 2, token: NOOP_TARGET, operator: address(0), identifier: 0}),
            _emptyCall(),
            0
        );

        require(!ok, "expected executeAtomic to revert");
        require(bytes4(ret) == ArbitrageExecutor.CallFailed.selector, "wrong error type");

        (uint8 leg,) = abi.decode(_stripSelector(ret), (uint8, bytes));
        require(leg == 1, "expected leg 1 (buy) to be reported as failing");
    }

    function test_RevertsOnSellLegFailure() public {
        RevertingTarget bad = new RevertingTarget();

        (bool ok, bytes memory ret) = _execLowLevel(
            bytes32(0),
            _emptyCall(), // buy leg succeeds trivially (no-code target, empty data)
            _emptyFunding(),
            _dummyApproval(), // succeeds, so execution reaches the sell leg below
            ArbitrageExecutor.Call({target: address(bad), value: 0, data: abi.encodeCall(RevertingTarget.boom, ())}),
            0
        );

        require(!ok, "expected executeAtomic to revert");
        require(bytes4(ret) == ArbitrageExecutor.CallFailed.selector, "wrong error type");

        (uint8 leg,) = abi.decode(_stripSelector(ret), (uint8, bytes));
        require(leg == 2, "expected leg 2 (sell) to be reported as failing");
    }

    // --- ERC721 buy -> approve -> sell round trip ---

    function test_BuySellERC721_HappyPath() public {
        MockERC721 nft = new MockERC721();
        MockBuy721 buy = new MockBuy721();
        MockSell721 sell = new MockSell721();

        uint256 tokenId = 7;
        nft.mint(address(buy), tokenId);

        uint256 buyPrice = 1 ether;

        ArbitrageExecutor.Call memory buyCall = ArbitrageExecutor.Call({
            target: address(buy),
            value: buyPrice,
            data: abi.encodeCall(MockBuy721.fulfill, (nft, address(executor), tokenId))
        });

        ArbitrageExecutor.Call memory sellCall = ArbitrageExecutor.Call({
            target: address(sell),
            value: 0,
            data: abi.encodeCall(MockSell721.fulfill, (nft, address(executor), tokenId))
        });

        ArbitrageExecutor.Approval memory approval = ArbitrageExecutor.Approval({
            itemType: 2,
            token: address(nft),
            operator: address(sell),
            identifier: tokenId
        });

        executor.executeAtomic{value: buyPrice}(bytes32(uint256(1)), buyCall, _emptyFunding(), approval, sellCall, 0);

        require(nft.ownerOf(tokenId) == address(sell), "nft did not end up with sell target");
        require(nft.getApproved(tokenId) == address(0), "stale per-token approval");
        require(address(buy).balance == buyPrice, "buy target did not receive payment");
    }

    // --- ERC1155 buy -> approve -> sell round trip (the regression this fix targets) ---

    function test_BuySellERC1155_HappyPath() public {
        MockERC1155 nft = new MockERC1155();
        MockBuy1155 buy = new MockBuy1155();
        MockSell1155 sell = new MockSell1155();

        uint256 id = 42;
        uint256 amount = 3;
        nft.mint(address(buy), id, amount);

        uint256 buyPrice = 2 ether;

        ArbitrageExecutor.Call memory buyCall = ArbitrageExecutor.Call({
            target: address(buy),
            value: buyPrice,
            data: abi.encodeCall(MockBuy1155.fulfill, (nft, address(executor), id, amount))
        });

        ArbitrageExecutor.Call memory sellCall = ArbitrageExecutor.Call({
            target: address(sell),
            value: 0,
            data: abi.encodeCall(MockSell1155.fulfill, (nft, address(executor), buyer, id, amount))
        });

        ArbitrageExecutor.Approval memory approval = ArbitrageExecutor.Approval({
            itemType: 3,
            token: address(nft),
            operator: address(sell),
            identifier: 0
        });

        // Without the onERC1155Received hook this call reverts inside the BUY leg,
        // because MockERC1155.safeTransferFrom enforces the EIP-1155 receiver check.
        executor.executeAtomic{value: buyPrice}(bytes32(uint256(2)), buyCall, _emptyFunding(), approval, sellCall, 0);

        require(nft.balanceOf(id, buyer) == amount, "buyer did not receive the NFTs");
        require(nft.balanceOf(id, address(executor)) == 0, "executor should not retain balance");
        require(!nft.isApprovedForAll(address(executor), address(sell)), "operator approval was not revoked");
    }

    // --- ERC20 funding approve-reset pattern ---

    function test_FundingApprove_ResetsToZeroFirst() public {
        StrictERC20 token = new StrictERC20();
        address spender = address(0xCAFE);

        token.mint(address(this), 10 ether);
        token.approve(address(executor), 10 ether);

        // First call leaves allowance(executor, spender) non-zero (spender never spends it).
        executor.executeAtomic(
            bytes32(uint256(3)),
            _emptyCall(),
            ArbitrageExecutor.Funding({token: address(token), amount: 1 ether, spender: spender}),
            _dummyApproval(),
            _emptyCall(),
            0
        );
        require(token.allowance(address(executor), spender) == 1 ether, "unexpected allowance after first call");

        // Without resetting to zero first, StrictERC20 would revert here (non-zero -> non-zero).
        executor.executeAtomic(
            bytes32(uint256(4)),
            _emptyCall(),
            ArbitrageExecutor.Funding({token: address(token), amount: 2 ether, spender: spender}),
            _dummyApproval(),
            _emptyCall(),
            0
        );
        require(token.allowance(address(executor), spender) == 2 ether, "unexpected allowance after second call");
    }

    // --- standing token approvals (e.g. WETH -> conduit, set up once) ---

    function test_ApproveToken_GrantsStandingAllowance() public {
        MockERC20 token = new MockERC20();
        address spender = address(0xCAFE);

        executor.approveToken(address(token), spender, 5 ether);
        require(token.allowance(address(executor), spender) == 5 ether, "unexpected allowance");
    }

    function test_ApproveToken_ResetsToZeroFirst() public {
        StrictERC20 token = new StrictERC20();
        address spender = address(0xCAFE);

        executor.approveToken(address(token), spender, 1 ether);
        require(token.allowance(address(executor), spender) == 1 ether, "unexpected allowance after first call");

        // Without resetting to zero first, StrictERC20 would revert here (non-zero -> non-zero).
        executor.approveToken(address(token), spender, 2 ether);
        require(token.allowance(address(executor), spender) == 2 ether, "unexpected allowance after second call");
    }

    function test_ApproveToken_RevertsIfNotOwner() public {
        vm.prank(notOwner);
        vm.expectRevert(ArbitrageExecutor.NotOwner.selector);
        executor.approveToken(address(0x1234), address(0xCAFE), 1 ether);
    }

    // --- sweeps ---


    function test_PayoutAsEthWithBuilderTip_DoesNotStealTip() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        executor.setAmountForWithdrawal(0, true);
        wethToken.mint(address(executor), 3 ether);
        vm.deal(address(wethToken), 3 ether);

        uint256 tip = 0.01 ether;
        uint256 coinbaseBefore = block.coinbase.balance;
        uint256 ownerEthBefore = address(this).balance;

        executor.executeAtomic{value: tip}(bytes32(uint256(12)), buyLeg, _emptyFunding(), approval, sellLeg, tip);

        require(block.coinbase.balance == coinbaseBefore + tip, "builder did not receive the tip");
        // owner is also the caller here, so it paid `tip` as msg.value and got it back via the builder tip call only
        // if owner == coinbase; since they differ in this test, owner's balance nets out as -tip (paid) + 3 ether (swept).
        require(
            address(this).balance == ownerEthBefore - tip + 3 ether, "owner did not receive exactly the unwrapped WETH"
        );
        require(address(executor).balance == 0, "executor should not retain any ETH");
    }

    function test_SweepETH() public {
        (bool ok,) = address(executor).call{value: 1 ether}("");
        require(ok, "funding executor failed");

        uint256 before = notOwner.balance;
        executor.sweepETH(payable(notOwner));
        require(notOwner.balance == before + 1 ether, "eth not swept");
    }

    function test_SweepETH_RevertsIfNotOwner() public {
        vm.prank(notOwner);
        vm.expectRevert(ArbitrageExecutor.NotOwner.selector);
        executor.sweepETH(payable(notOwner));
    }

    function test_SweepERC20() public {
        MockERC20 token = new MockERC20();
        token.mint(address(executor), 5 ether);

        executor.sweepERC20(address(token), notOwner, 5 ether);
        require(token.balanceOf(notOwner) == 5 ether, "erc20 not swept");
    }

    function test_SweepERC721_RecoversStuckToken() public {
        MockERC721 nft = new MockERC721();
        nft.mint(address(executor), 1);

        executor.sweepERC721(address(nft), notOwner, 1);
        require(nft.ownerOf(1) == notOwner, "erc721 not recovered");
    }

    function test_SweepERC1155_RecoversStuckToken() public {
        MockERC1155 nft = new MockERC1155();
        nft.mint(address(executor), 9, 4);

        executor.sweepERC1155(address(nft), notOwner, 9, 4);
        require(nft.balanceOf(9, notOwner) == 4, "erc1155 not recovered");
    }

    function test_SweepERC721_RevertsIfNotOwner() public {
        MockERC721 nft = new MockERC721();
        nft.mint(address(executor), 1);

        vm.prank(notOwner);
        vm.expectRevert(ArbitrageExecutor.NotOwner.selector);
        executor.sweepERC721(address(nft), notOwner, 1);
    }

    // --- receiver hook selectors ---

    function test_ReceiverHooksReturnCorrectMagicValues() public {
        require(
            executor.onERC721Received(address(0), address(0), 0, "") == 0x150b7a02, "bad onERC721Received selector"
        );
        require(
            executor.onERC1155Received(address(0), address(0), 0, 0, "") == 0xf23a6e61,
            "bad onERC1155Received selector"
        );

        uint256[] memory ids = new uint256[](0);
        uint256[] memory amounts = new uint256[](0);
        require(
            executor.onERC1155BatchReceived(address(0), address(0), ids, amounts, "") == 0xbc197c81,
            "bad onERC1155BatchReceived selector"
        );
    }

    // --- constructor WETH validation ---

    function test_Constructor_RevertsIfWethIsNotAContract() public {
        address eoaLikeAddress = address(0x7777);
        vm.expectRevert(abi.encodeWithSelector(ArbitrageExecutor.NotAContract.selector, eoaLikeAddress));
        new ArbitrageExecutor(address(this), eoaLikeAddress);
    }

    // --- buy/sell target must be a contract ---

    function test_ExecuteAtomic_RevertsIfBuyTargetHasNoCode() public {
        address eoaLikeAddress = address(0x7777);
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();

        vm.expectRevert(abi.encodeWithSelector(ArbitrageExecutor.NotAContract.selector, eoaLikeAddress));
        executor.executeAtomic(
            bytes32(0),
            ArbitrageExecutor.Call({target: eoaLikeAddress, value: 0, data: ""}),
            _emptyFunding(),
            ArbitrageExecutor.Approval({itemType: 2, token: address(0), operator: address(0), identifier: 0}),
            sellLeg,
            0
        );
    }

    // --- automatic WETH payout ---

    function test_PayoutWETH_SweepsBalanceToOwnerAfterExecution() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        // Simulates WETH already sitting on the executor (e.g. leftover sale proceeds).
        wethToken.mint(address(executor), 3 ether);

        executor.executeAtomic(bytes32(uint256(5)), buyLeg, _emptyFunding(), approval, sellLeg, 0);

        require(wethToken.balanceOf(address(executor)) == 0, "executor should not keep WETH");
        require(wethToken.balanceOf(address(this)) == 3 ether, "owner did not receive swept WETH");
    }

    function test_PayoutWETH_NoOpWhenBalanceIsZero() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        executor.executeAtomic(bytes32(uint256(6)), buyLeg, _emptyFunding(), approval, sellLeg, 0);

        require(wethToken.balanceOf(address(executor)) == 0, "unexpected WETH balance");
    }

    function test_SetAmountForWithdrawal_RevertsIfNotOwner() public {
        vm.prank(notOwner);
        vm.expectRevert(ArbitrageExecutor.NotOwner.selector);
        executor.setAmountForWithdrawal(1 ether, false);
    }

    function test_PayoutWETH_WithholdsBelowThreshold() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        executor.setAmountForWithdrawal(5 ether, false);
        wethToken.mint(address(executor), 3 ether);

        executor.executeAtomic(bytes32(uint256(7)), buyLeg, _emptyFunding(), approval, sellLeg, 0);

        require(wethToken.balanceOf(address(executor)) == 3 ether, "WETH should stay on executor below threshold");
        require(wethToken.balanceOf(address(this)) == 0, "owner should not have received anything yet");
    }

    function test_PayoutWETH_SweepsOnceThresholdReached() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        executor.setAmountForWithdrawal(5 ether, false);
        wethToken.mint(address(executor), 3 ether);
        executor.executeAtomic(bytes32(uint256(8)), buyLeg, _emptyFunding(), approval, sellLeg, 0);
        require(wethToken.balanceOf(address(executor)) == 3 ether, "sanity: still below threshold");

        // A second trade's proceeds push the balance up to the threshold.
        wethToken.mint(address(executor), 2 ether);
        executor.executeAtomic(bytes32(uint256(9)), buyLeg, _emptyFunding(), approval, sellLeg, 0);

        require(wethToken.balanceOf(address(executor)) == 0, "executor should sweep once threshold is reached");
        require(wethToken.balanceOf(address(this)) == 5 ether, "owner did not receive the full accumulated balance");
    }

    function test_PayoutWETH_ConvertsToEthWhenPayoutAsEthEnabled() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        executor.setAmountForWithdrawal(0, true);
        wethToken.mint(address(executor), 3 ether);
        // Real WETH9 always holds enough ETH to back every wrapped unit; the
        // mock needs the same backing deposited explicitly for its withdraw().
        vm.deal(address(wethToken), 3 ether);

        uint256 ownerEthBefore = address(this).balance;

        executor.executeAtomic(bytes32(uint256(10)), buyLeg, _emptyFunding(), approval, sellLeg, 0);

        require(wethToken.balanceOf(address(executor)) == 0, "executor should not keep WETH");
        require(address(executor).balance == 0, "executor should not keep unwrapped ETH either");
        require(address(this).balance == ownerEthBefore + 3 ether, "owner did not receive native ETH");
    }

    function test_PayoutWETH_KeepsWethWhenPayoutAsEthDisabled() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        executor.setAmountForWithdrawal(0, false);
        wethToken.mint(address(executor), 3 ether);

        executor.executeAtomic(bytes32(uint256(11)), buyLeg, _emptyFunding(), approval, sellLeg, 0);

        require(wethToken.balanceOf(address(this)) == 3 ether, "owner should receive WETH, not ETH, by default");
    }

    // --- builder tip ---

    function test_BuilderTip_PaidToCoinbaseOnSuccessfulTrade() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        uint256 tip = 0.01 ether;
        uint256 coinbaseBefore = block.coinbase.balance;

        executor.executeAtomic{value: tip}(bytes32(uint256(8)), buyLeg, _emptyFunding(), approval, sellLeg, tip);

        require(block.coinbase.balance == coinbaseBefore + tip, "builder did not receive the tip");
    }

    function test_BuilderTip_RequiredValueIncludesTip() public {
        ArbitrageExecutor.Call memory buyLeg = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg = _emptyCall();
        ArbitrageExecutor.Approval memory approval = _dummyApproval();

        uint256 tip = 0.01 ether;

        // Sending only msg.value == tip, with no value earmarked for either leg,
        // should revert: the contract requires buy.value + sell.value + builderTip,
        // so this is short by the implicit zero legs... i.e. it must actually succeed
        // here (both legs are zero-value), and fail if the tip itself isn't covered.
        (bool okShort,) = _execLowLevel(
            bytes32(uint256(9)), buyLeg, _emptyFunding(), approval, sellLeg, 0, tip
        );
        require(!okShort, "expected revert when msg.value omits the builder tip");

        ArbitrageExecutor.Call memory buyLeg2 = _emptyCall();
        ArbitrageExecutor.Call memory sellLeg2 = _emptyCall();
        ArbitrageExecutor.Approval memory approval2 = _dummyApproval();

        (bool okFull,) = _execLowLevel(
            bytes32(uint256(10)), buyLeg2, _emptyFunding(), approval2, sellLeg2, tip, tip
        );
        require(okFull, "expected success when msg.value covers the builder tip");
    }

    function test_BuilderTip_NotPaidWhenTradeReverts() public {
        RevertingTarget bad = new RevertingTarget();
        uint256 tip = 0.01 ether;
        uint256 coinbaseBefore = block.coinbase.balance;

        (bool ok,) = _execLowLevel(
            bytes32(0),
            ArbitrageExecutor.Call({target: address(bad), value: 0, data: abi.encodeCall(RevertingTarget.boom, ())}),
            _emptyFunding(),
            ArbitrageExecutor.Approval({itemType: 2, token: NOOP_TARGET, operator: address(0), identifier: 0}),
            _emptyCall(),
            tip,
            tip
        );

        require(!ok, "expected executeAtomic to revert");
        require(block.coinbase.balance == coinbaseBefore, "builder should not be paid when the trade fails");
    }
}
