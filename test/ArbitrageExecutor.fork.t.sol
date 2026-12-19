// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import {ArbitrageExecutor} from "../contracts/ArbitrageExecutor.sol";
import {MockERC721, MockERC1155, NoopTarget} from "./ArbitrageExecutor.t.sol";

// Fork tests: exercise ArbitrageExecutor against the REAL Seaport 1.6 and WETH9
// contracts on a forked mainnet, instead of the hand-written mocks used in
// ArbitrageExecutor.t.sol. This is what actually proves Seaport behaves the way
// the mocks assume (in particular: that the ERC1155 buy leg needs the receiver
// hook, and that ERC721 does not).
//
// Requires network access and a mainnet RPC endpoint. Run with:
//   RPC_URL=<your mainnet rpc> forge test --match-path test/ArbitrageExecutor.fork.t.sol -vv
//
// RPC_URL is read at runtime via vm.envString and never written into this file,
// so it's safe to commit even though the project's .env holds a real API key.

interface IVmFork {
    function createSelectFork(string calldata urlOrAlias) external returns (uint256);
    function envString(string calldata name) external view returns (string memory);
    function prank(address) external;
    function deal(address, uint256) external;
    function sign(uint256 privateKey, bytes32 digest) external pure returns (uint8 v, bytes32 r, bytes32 s);
    function addr(uint256 privateKey) external pure returns (address);
}

address constant VM_ADDRESS_FORK = address(uint160(uint256(keccak256("hevm cheat code"))));

// Public, well-known mainnet contract addresses (not secrets, safe to hardcode).
address constant SEAPORT = 0x0000000000000068F116a894984e2DB1123eB395; // Seaport 1.6
address constant WETH9 = 0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2;

uint8 constant ITEM_TYPE_NATIVE = 0;
uint8 constant ITEM_TYPE_ERC20 = 1;
uint8 constant ITEM_TYPE_ERC721 = 2;
uint8 constant ITEM_TYPE_ERC1155 = 3;
uint8 constant ORDER_TYPE_FULL_OPEN = 0;

struct OfferItem {
    uint8 itemType;
    address token;
    uint256 identifierOrCriteria;
    uint256 startAmount;
    uint256 endAmount;
}

struct ConsiderationItem {
    uint8 itemType;
    address token;
    uint256 identifierOrCriteria;
    uint256 startAmount;
    uint256 endAmount;
    address payable recipient;
}

// Used only for getOrderHash()/signing: identical to OrderParameters but carries
// the offerer's counter instead of totalOriginalConsiderationItems.
struct OrderComponents {
    address offerer;
    address zone;
    OfferItem[] offer;
    ConsiderationItem[] consideration;
    uint8 orderType;
    uint256 startTime;
    uint256 endTime;
    bytes32 zoneHash;
    uint256 salt;
    bytes32 conduitKey;
    uint256 counter;
}

struct OrderParameters {
    address offerer;
    address zone;
    OfferItem[] offer;
    ConsiderationItem[] consideration;
    uint8 orderType;
    uint256 startTime;
    uint256 endTime;
    bytes32 zoneHash;
    uint256 salt;
    bytes32 conduitKey;
    uint256 totalOriginalConsiderationItems;
}

struct SeaportOrder {
    OrderParameters parameters;
    bytes signature;
}

// Only used for matchAdvancedOrders: like SeaportOrder, but with the fill-fraction
// and zone extraData fields that advanced (as opposed to basic) fulfillment needs.
struct AdvancedOrder {
    OrderParameters parameters;
    uint120 numerator;
    uint120 denominator;
    bytes signature;
    bytes extraData;
}

// Always passed empty in these tests (no criteria-based/collection orders), but the
// real type is still required for matchAdvancedOrders' calldata to ABI-encode correctly.
struct CriteriaResolver {
    uint256 orderIndex;
    uint8 side;
    uint256 index;
    uint256 identifier;
    bytes32[] criteriaProof;
}

struct FulfillmentComponent {
    uint256 orderIndex;
    uint256 itemIndex;
}

struct Fulfillment {
    FulfillmentComponent[] offerComponents;
    FulfillmentComponent[] considerationComponents;
}

interface ISeaport {
    function information() external view returns (string memory version, bytes32 domainSeparator, address conduitController);
    function getOrderHash(OrderComponents calldata order) external view returns (bytes32 orderHash);
    function getCounter(address offerer) external view returns (uint256 counter);
    function fulfillOrder(SeaportOrder calldata order, bytes32 fulfillerConduitKey) external payable returns (bool);
    function matchAdvancedOrders(
        AdvancedOrder[] calldata orders,
        CriteriaResolver[] calldata criteriaResolvers,
        Fulfillment[] calldata fulfillments,
        address recipient
    ) external payable returns (bytes memory);
}

interface IWETH9 {
    function deposit() external payable;
    function approve(address spender, uint256 amount) external returns (bool);
    function balanceOf(address account) external view returns (uint256);
}

contract ArbitrageExecutorForkTest {
    IVmFork constant vm = IVmFork(VM_ADDRESS_FORK);
    ISeaport constant seaport = ISeaport(SEAPORT);
    IWETH9 constant weth = IWETH9(WETH9);

    ArbitrageExecutor executor;

    // Test-only EOAs. Deliberately NOT memorable "book" keys like 0xA11CE/0xB0B:
    // this is a fork of REAL mainnet, and those exact addresses turned out to
    // already have real contracts deployed on them (a classic fork-test trap).
    // Hashing an arbitrary label gives an address with negligible collision risk.
    uint256 constant SELLER_A_PK = uint256(keccak256("ArbitrageExecutor.fork.sellerA")); // lists NFT for ETH
    uint256 constant SELLER_B_PK = uint256(keccak256("ArbitrageExecutor.fork.sellerB")); // bids WETH on it
    address sellerA;
    address sellerB;
    uint256 ownerWethBefore;

    function setUp() public {
        vm.createSelectFork(vm.envString("RPC_URL"));

        sellerA = vm.addr(SELLER_A_PK);
        sellerB = vm.addr(SELLER_B_PK);
        require(sellerA.code.length == 0, "sellerA unexpectedly has code on this fork");
        require(sellerB.code.length == 0, "sellerB unexpectedly has code on this fork");

        executor = new ArbitrageExecutor(address(this), WETH9);
        vm.deal(address(this), 100 ether);
        // The forked chain may already have a non-zero balance sitting at forge's
        // deterministic test-contract address; compare deltas, not absolutes.
        ownerWethBefore = weth.balanceOf(address(this));
    }

    function _emptyFunding() internal pure returns (ArbitrageExecutor.Funding memory) {
        return ArbitrageExecutor.Funding({token: address(0), amount: 0, spender: address(0)});
    }

    function _toOrderParameters(OrderComponents memory c) internal pure returns (OrderParameters memory p) {
        p.offerer = c.offerer;
        p.zone = c.zone;
        p.offer = c.offer;
        p.consideration = c.consideration;
        p.orderType = c.orderType;
        p.startTime = c.startTime;
        p.endTime = c.endTime;
        p.zoneHash = c.zoneHash;
        p.salt = c.salt;
        p.conduitKey = c.conduitKey;
        p.totalOriginalConsiderationItems = c.consideration.length;
    }

    // Hashes and signs against the REAL Seaport's own getOrderHash()/information(),
    // so there is no hand-rolled EIP-712 typehash logic to get subtly wrong here.
    function _signOrder(OrderComponents memory components, uint256 pk) internal view returns (bytes memory signature) {
        bytes32 orderHash = seaport.getOrderHash(components);
        (, bytes32 domainSeparator,) = seaport.information();
        bytes32 digest = keccak256(abi.encodePacked(bytes2(0x1901), domainSeparator, orderHash));
        (uint8 v, bytes32 r, bytes32 s) = vm.sign(pk, digest);
        signature = abi.encodePacked(r, s, v);
    }

    // A "listing": offerer gives up offerItem, wants `price` native ETH back.
    function _buildListing(address offerer, OfferItem memory offerItem, uint256 price, uint256 salt)
        internal
        view
        returns (OrderComponents memory c)
    {
        c.offerer = offerer;
        c.offer = new OfferItem[](1);
        c.offer[0] = offerItem;
        c.consideration = new ConsiderationItem[](1);
        c.consideration[0] = ConsiderationItem({
            itemType: ITEM_TYPE_NATIVE,
            token: address(0),
            identifierOrCriteria: 0,
            startAmount: price,
            endAmount: price,
            recipient: payable(offerer)
        });
        c.orderType = ORDER_TYPE_FULL_OPEN;
        c.startTime = 0;
        c.endTime = block.timestamp + 1 days;
        c.zoneHash = bytes32(0);
        c.salt = salt;
        c.conduitKey = bytes32(0);
        c.counter = seaport.getCounter(offerer);
    }

    // A "bid": offerer gives up `price` WETH, wants considerationItem (the NFT) back.
    function _buildBid(address offerer, uint256 price, ConsiderationItem memory considerationItem, uint256 salt)
        internal
        view
        returns (OrderComponents memory c)
    {
        c.offerer = offerer;
        c.offer = new OfferItem[](1);
        c.offer[0] = OfferItem({
            itemType: ITEM_TYPE_ERC20,
            token: WETH9,
            identifierOrCriteria: 0,
            startAmount: price,
            endAmount: price
        });
        c.consideration = new ConsiderationItem[](1);
        c.consideration[0] = considerationItem;
        c.orderType = ORDER_TYPE_FULL_OPEN;
        c.startTime = 0;
        c.endTime = block.timestamp + 1 days;
        c.zoneHash = bytes32(0);
        c.salt = salt;
        c.conduitKey = bytes32(0);
        c.counter = seaport.getCounter(offerer);
    }

    // ERC721 round trip through the real Seaport: sellerA lists the NFT for ETH,
    // the executor buys it, then immediately resells it into sellerB's WETH bid.
    function test_Fork_BuySellERC721_ThroughRealSeaport() public {
        MockERC721 nft = new MockERC721();
        uint256 tokenId = 1;
        nft.mint(sellerA, tokenId);

        vm.prank(sellerA);
        nft.setApprovalForAll(SEAPORT, true);

        uint256 price = 1 ether;

        OrderComponents memory listing = _buildListing(
            sellerA,
            OfferItem({itemType: ITEM_TYPE_ERC721, token: address(nft), identifierOrCriteria: tokenId, startAmount: 1, endAmount: 1}),
            price,
            1
        );
        SeaportOrder memory listingOrder =
            SeaportOrder({parameters: _toOrderParameters(listing), signature: _signOrder(listing, SELLER_A_PK)});

        vm.deal(sellerB, price);
        vm.prank(sellerB);
        weth.deposit{value: price}();
        vm.prank(sellerB);
        weth.approve(SEAPORT, price);

        OrderComponents memory bid = _buildBid(
            sellerB,
            price,
            ConsiderationItem({
                itemType: ITEM_TYPE_ERC721,
                token: address(nft),
                identifierOrCriteria: tokenId,
                startAmount: 1,
                endAmount: 1,
                recipient: payable(sellerB)
            }),
            2
        );
        SeaportOrder memory bidOrder =
            SeaportOrder({parameters: _toOrderParameters(bid), signature: _signOrder(bid, SELLER_B_PK)});

        ArbitrageExecutor.Call memory buyCall = ArbitrageExecutor.Call({
            target: SEAPORT,
            value: price,
            data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, listingOrder, bytes32(0))
        });
        ArbitrageExecutor.Call memory sellCall = ArbitrageExecutor.Call({
            target: SEAPORT,
            value: 0,
            data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, bidOrder, bytes32(0))
        });
        ArbitrageExecutor.Approval memory approval =
            ArbitrageExecutor.Approval({itemType: 2, token: address(nft), operator: SEAPORT, identifier: tokenId});

        executor.executeAtomic{value: price}(bytes32(uint256(100)), buyCall, _emptyFunding(), approval, sellCall, 0);

        require(nft.ownerOf(tokenId) == sellerB, "sellerB did not end up with the NFT");
        require(weth.balanceOf(address(executor)) == 0, "executor should not retain WETH");
        require(
            weth.balanceOf(address(this)) == ownerWethBefore + price,
            "owner did not receive proceeds via auto WETH payout"
        );
    }

    // Same round trip for ERC1155 through the real Seaport. This is the decisive
    // check for the fix: without onERC1155Received, the BUY leg below reverts
    // inside the real Seaport's token transfer, not inside our own mock.
    function test_Fork_BuySellERC1155_ThroughRealSeaport() public {
        MockERC1155 nft = new MockERC1155();
        uint256 id = 7;
        uint256 amount = 3;
        nft.mint(sellerA, id, amount);

        vm.prank(sellerA);
        nft.setApprovalForAll(SEAPORT, true);

        uint256 price = 1 ether;

        OrderComponents memory listing = _buildListing(
            sellerA,
            OfferItem({itemType: ITEM_TYPE_ERC1155, token: address(nft), identifierOrCriteria: id, startAmount: amount, endAmount: amount}),
            price,
            1
        );
        SeaportOrder memory listingOrder =
            SeaportOrder({parameters: _toOrderParameters(listing), signature: _signOrder(listing, SELLER_A_PK)});

        vm.deal(sellerB, price);
        vm.prank(sellerB);
        weth.deposit{value: price}();
        vm.prank(sellerB);
        weth.approve(SEAPORT, price);

        OrderComponents memory bid = _buildBid(
            sellerB,
            price,
            ConsiderationItem({
                itemType: ITEM_TYPE_ERC1155,
                token: address(nft),
                identifierOrCriteria: id,
                startAmount: amount,
                endAmount: amount,
                recipient: payable(sellerB)
            }),
            2
        );
        SeaportOrder memory bidOrder =
            SeaportOrder({parameters: _toOrderParameters(bid), signature: _signOrder(bid, SELLER_B_PK)});

        ArbitrageExecutor.Call memory buyCall = ArbitrageExecutor.Call({
            target: SEAPORT,
            value: price,
            data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, listingOrder, bytes32(0))
        });
        ArbitrageExecutor.Call memory sellCall = ArbitrageExecutor.Call({
            target: SEAPORT,
            value: 0,
            data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, bidOrder, bytes32(0))
        });
        ArbitrageExecutor.Approval memory approval =
            ArbitrageExecutor.Approval({itemType: 3, token: address(nft), operator: SEAPORT, identifier: 0});

        executor.executeAtomic{value: price}(bytes32(uint256(200)), buyCall, _emptyFunding(), approval, sellCall, 0);

        require(nft.balanceOf(id, sellerB) == amount, "sellerB did not end up with the tokens");
        require(nft.balanceOf(id, address(executor)) == 0, "executor should not retain balance");
        require(weth.balanceOf(address(executor)) == 0, "executor should not retain WETH");
        require(
            weth.balanceOf(address(this)) == ownerWethBefore + price,
            "owner did not receive proceeds via auto WETH payout"
        );
    }


    function _buildBidOrderComponents(
        address bidder,
        uint256 bidAmount,
        address nftToken,
        uint256 tokenId,
        uint256 feeCut,
        address feeRecipient,
        uint256 salt
    ) internal view returns (OrderComponents memory c) {
        c.offerer = bidder;
        c.offer = new OfferItem[](1);
        c.offer[0] =
            OfferItem({itemType: ITEM_TYPE_ERC20, token: WETH9, identifierOrCriteria: 0, startAmount: bidAmount, endAmount: bidAmount});
        c.consideration = new ConsiderationItem[](2);
        c.consideration[0] = ConsiderationItem({
            itemType: ITEM_TYPE_ERC721,
            token: nftToken,
            identifierOrCriteria: tokenId,
            startAmount: 1,
            endAmount: 1,
            recipient: payable(bidder)
        });
        c.consideration[1] = ConsiderationItem({
            itemType: ITEM_TYPE_ERC20,
            token: WETH9,
            identifierOrCriteria: 0,
            startAmount: feeCut,
            endAmount: feeCut,
            recipient: payable(feeRecipient)
        });
        c.orderType = ORDER_TYPE_FULL_OPEN;
        c.startTime = 0;
        c.endTime = block.timestamp + 1 days;
        c.zoneHash = bytes32(0);
        c.salt = salt;
        c.conduitKey = bytes32(0);
        c.counter = seaport.getCounter(bidder);
    }

    // The seller's side of the match: an ad-hoc order the executor itself "signs" by
    // simply being msg.sender == offerer (Seaport skips signature checks in that
    // case), so there is no private key to manage for this leg at all.
    function _buildSelfAcceptOrderComponents(address seller, address nftToken, uint256 tokenId, uint256 netAmount, uint256 salt)
        internal
        view
        returns (OrderComponents memory c)
    {
        c.offerer = seller;
        c.offer = new OfferItem[](1);
        c.offer[0] =
            OfferItem({itemType: ITEM_TYPE_ERC721, token: nftToken, identifierOrCriteria: tokenId, startAmount: 1, endAmount: 1});
        c.consideration = new ConsiderationItem[](1);
        c.consideration[0] = ConsiderationItem({
            itemType: ITEM_TYPE_ERC20,
            token: WETH9,
            identifierOrCriteria: 0,
            startAmount: netAmount,
            endAmount: netAmount,
            recipient: payable(seller)
        });
        c.orderType = ORDER_TYPE_FULL_OPEN;
        c.startTime = 0;
        c.endTime = block.timestamp + 1 days;
        c.zoneHash = bytes32(0);
        c.salt = salt;
        c.conduitKey = bytes32(0);
        c.counter = seaport.getCounter(seller);
    }

    function _toAdvancedOrder(OrderComponents memory c, bytes memory signature) internal pure returns (AdvancedOrder memory ao) {
        ao.parameters = _toOrderParameters(c);
        ao.numerator = 1;
        ao.denominator = 1;
        ao.signature = signature;
        ao.extraData = "";
    }

    // Mirrors the fulfillment-component layout observed on mainnet tx
    // 0x2bc187742197b13d88ccbf7bb220c40c726a01fdc574fb011214f9a971928140 (a real
    // "accept bid" transaction): order 0 is the bid, order 1 is the accept/listing
    // side. The bid's single WETH offer item is referenced by TWO fulfillments —
    // once to pay the seller (cross-order) and once to pay the marketplace fee
    // (same-order, the bid's own offer funding its own second consideration item).
    // Neither the seller nor any third party ever needs to approve/spend their own
    // WETH for the fee: it all comes out of the bidder's single offer+approval.
    function _buildAcceptBidFulfillments() internal pure returns (Fulfillment[] memory f) {
        f = new Fulfillment[](3);

        FulfillmentComponent[] memory nftOffer = new FulfillmentComponent[](1);
        nftOffer[0] = FulfillmentComponent({orderIndex: 1, itemIndex: 0});
        FulfillmentComponent[] memory nftConsideration = new FulfillmentComponent[](1);
        nftConsideration[0] = FulfillmentComponent({orderIndex: 0, itemIndex: 0});
        f[0] = Fulfillment({offerComponents: nftOffer, considerationComponents: nftConsideration});

        FulfillmentComponent[] memory wethOfferForSeller = new FulfillmentComponent[](1);
        wethOfferForSeller[0] = FulfillmentComponent({orderIndex: 0, itemIndex: 0});
        FulfillmentComponent[] memory wethConsiderationForSeller = new FulfillmentComponent[](1);
        wethConsiderationForSeller[0] = FulfillmentComponent({orderIndex: 1, itemIndex: 0});
        f[1] = Fulfillment({offerComponents: wethOfferForSeller, considerationComponents: wethConsiderationForSeller});

        FulfillmentComponent[] memory wethOfferForFee = new FulfillmentComponent[](1);
        wethOfferForFee[0] = FulfillmentComponent({orderIndex: 0, itemIndex: 0});
        FulfillmentComponent[] memory wethConsiderationForFee = new FulfillmentComponent[](1);
        wethConsiderationForFee[0] = FulfillmentComponent({orderIndex: 0, itemIndex: 1});
        f[2] = Fulfillment({offerComponents: wethOfferForFee, considerationComponents: wethConsiderationForFee});
    }

    // BUY as before (plain fulfillOrder against sellerA's ETH listing), then SELL
    // via matchAdvancedOrders accepting sellerB's WETH bid — the real-world
    // "accept offer" mechanism, verified against mainnet tx
    // 0x2bc187742197b13d88ccbf7bb220c40c726a01fdc574fb011214f9a971928140. Confirms
    // the earlier fee-split finding was a test-harness artifact (wrong Seaport
    // function), not an actual gap in ArbitrageExecutor: the marketplace fee comes
    // entirely out of the bidder's own WETH offer, so the executor never needs to
    // approve/spend its own WETH to pay it.
    function test_Fork_AcceptBidViaMatchAdvancedOrders() public {
        MockERC721 nft = new MockERC721();
        uint256 tokenId = 1;
        nft.mint(sellerA, tokenId);
        vm.prank(sellerA);
        nft.setApprovalForAll(SEAPORT, true);

        uint256 listingPrice = 1 ether;
        OrderComponents memory listing = _buildListing(
            sellerA,
            OfferItem({itemType: ITEM_TYPE_ERC721, token: address(nft), identifierOrCriteria: tokenId, startAmount: 1, endAmount: 1}),
            listingPrice,
            1
        );
        SeaportOrder memory listingOrder =
            SeaportOrder({parameters: _toOrderParameters(listing), signature: _signOrder(listing, SELLER_A_PK)});

        ArbitrageExecutor.Call memory buyCall = ArbitrageExecutor.Call({
            target: SEAPORT,
            value: listingPrice,
            data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, listingOrder, bytes32(0))
        });

        address feeRecipient = address(0xFEE1);
        uint256 bidAmount = 1 ether;
        uint256 feeCut = (bidAmount * 25) / 1000; // 2.5%, same ratio as the real tx
        uint256 netAmount = bidAmount - feeCut;

        vm.deal(sellerB, bidAmount);
        vm.prank(sellerB);
        weth.deposit{value: bidAmount}();
        vm.prank(sellerB);
        weth.approve(SEAPORT, bidAmount);

        OrderComponents memory bid = _buildBidOrderComponents(sellerB, bidAmount, address(nft), tokenId, feeCut, feeRecipient, 2);
        OrderComponents memory accept = _buildSelfAcceptOrderComponents(address(executor), address(nft), tokenId, netAmount, 3);

        AdvancedOrder[] memory orders = new AdvancedOrder[](2);
        orders[0] = _toAdvancedOrder(bid, _signOrder(bid, SELLER_B_PK));
        orders[1] = _toAdvancedOrder(accept, ""); // msg.sender == offerer (executor): no signature needed

        ArbitrageExecutor.Call memory sellCall = ArbitrageExecutor.Call({
            target: SEAPORT,
            value: 0,
            data: abi.encodeWithSelector(
                ISeaport.matchAdvancedOrders.selector,
                orders,
                new CriteriaResolver[](0),
                _buildAcceptBidFulfillments(),
                address(executor)
            )
        });

        ArbitrageExecutor.Approval memory approval =
            ArbitrageExecutor.Approval({itemType: 2, token: address(nft), operator: SEAPORT, identifier: tokenId});

        executor.executeAtomic{value: listingPrice}(bytes32(uint256(400)), buyCall, _emptyFunding(), approval, sellCall, 0);

        require(nft.ownerOf(tokenId) == sellerB, "sellerB did not end up with the NFT");
        require(weth.balanceOf(feeRecipient) == feeCut, "fee recipient did not receive the fee cut");
        require(weth.balanceOf(address(executor)) == 0, "executor should not retain WETH");
        require(
            weth.balanceOf(address(this)) == ownerWethBefore + netAmount,
            "owner did not receive net proceeds via auto WETH payout"
        );
    }

    // Direct answer to "why would a multi-consideration order need the fulfiller
    // to pay the fee, instead of Seaport splitting the payment the way it does
    // for matchAdvancedOrders/fulfillBasicOrder's additionalRecipients?": because
    // fulfillOrder/fulfillAdvancedOrder (the GENERIC path, no match, no basic-order
    // additionalRecipients) has no such splitting logic at all — every
    // consideration item, regardless of token or count, is pulled from
    // msg.sender (the fulfiller) unconditionally. This fulfills the exact same
    // bid order built for the matchAdvancedOrders test above, but as a *single*
    // order via plain fulfillOrder, with the executor as fulfiller — and expects
    // it to revert on the WETH-fee consideration, because the executor never
    // approved anyone to spend its own WETH.
    function test_Fork_SingleOrderFulfillOrder_RevertsOnFeeConsideration_FulfillerMustPayIt() public {
        MockERC721 nft = new MockERC721();
        uint256 tokenId = 1;
        nft.mint(sellerA, tokenId);
        vm.prank(sellerA);
        nft.setApprovalForAll(SEAPORT, true);

        uint256 listingPrice = 1 ether;
        OrderComponents memory listing = _buildListing(
            sellerA,
            OfferItem({itemType: ITEM_TYPE_ERC721, token: address(nft), identifierOrCriteria: tokenId, startAmount: 1, endAmount: 1}),
            listingPrice,
            1
        );
        SeaportOrder memory listingOrder =
            SeaportOrder({parameters: _toOrderParameters(listing), signature: _signOrder(listing, SELLER_A_PK)});

        // Buy the NFT first (real Seaport), exactly as in the other tests, so the
        // executor genuinely owns it and has the usual NFT approval before trying
        // to accept the bid below.
        ArbitrageExecutor.Approval memory nftApproval =
            ArbitrageExecutor.Approval({itemType: 2, token: address(nft), operator: SEAPORT, identifier: tokenId});
        executor.executeAtomic{value: listingPrice}(
            bytes32(uint256(500)),
            ArbitrageExecutor.Call({
                target: SEAPORT,
                value: listingPrice,
                data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, listingOrder, bytes32(0))
            }),
            _emptyFunding(),
            nftApproval,
            ArbitrageExecutor.Call({target: address(new NoopTarget()), value: 0, data: ""}),
            0
        );
        require(nft.ownerOf(tokenId) == address(executor), "setup: executor should own the NFT by now");

        address feeRecipient = address(0xFEE1);
        uint256 bidAmount = 1 ether;
        uint256 feeCut = (bidAmount * 25) / 1000;

        vm.deal(sellerB, bidAmount);
        vm.prank(sellerB);
        weth.deposit{value: bidAmount}();
        vm.prank(sellerB);
        weth.approve(SEAPORT, bidAmount);

        // The exact same 2-consideration-item bid as in the matchAdvancedOrders
        // test — but this time fulfilled standalone, not matched against anything.
        OrderComponents memory bid = _buildBidOrderComponents(sellerB, bidAmount, address(nft), tokenId, feeCut, feeRecipient, 2);
        SeaportOrder memory bidOrder =
            SeaportOrder({parameters: _toOrderParameters(bid), signature: _signOrder(bid, SELLER_B_PK)});

        (bool ok, bytes memory ret) = address(executor).call(
            abi.encodeCall(
                ArbitrageExecutor.executeAtomic,
                (
                    bytes32(uint256(501)),
                    ArbitrageExecutor.Call({target: address(new NoopTarget()), value: 0, data: ""}),
                    _emptyFunding(),
                    ArbitrageExecutor.Approval({itemType: 2, token: address(nft), operator: SEAPORT, identifier: tokenId}),
                    ArbitrageExecutor.Call({
                        target: SEAPORT,
                        value: 0,
                        data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, bidOrder, bytes32(0))
                    }),
                    uint256(0)
                )
            )
        );

        require(!ok, "expected the sell leg to revert: executor has no WETH approval for the fee consideration");
        require(bytes4(ret) == ArbitrageExecutor.CallFailed.selector, "expected a CallFailed(2, ...) wrapping the revert");
    }

    // The fix: same exact scenario as the revert test above, except the owner
    // grants a one-time standing WETH approval to Seaport first (mirroring the
    // real mainnet tx's fulfiller, who had a pre-existing WETH approval to the
    // conduit from OpenSea's own "Approve WETH" UI flow, unrelated to this
    // specific trade). With that in place, the single-order fulfillOrder call
    // succeeds and correctly pays the fee out of the bid's own proceeds.
    function test_Fork_SingleOrderFulfillOrder_SucceedsOnceOwnerApprovesConduit() public {
        MockERC721 nft = new MockERC721();
        uint256 tokenId = 1;
        nft.mint(sellerA, tokenId);
        vm.prank(sellerA);
        nft.setApprovalForAll(SEAPORT, true);

        uint256 listingPrice = 1 ether;
        OrderComponents memory listing = _buildListing(
            sellerA,
            OfferItem({itemType: ITEM_TYPE_ERC721, token: address(nft), identifierOrCriteria: tokenId, startAmount: 1, endAmount: 1}),
            listingPrice,
            1
        );
        SeaportOrder memory listingOrder =
            SeaportOrder({parameters: _toOrderParameters(listing), signature: _signOrder(listing, SELLER_A_PK)});

        ArbitrageExecutor.Approval memory nftApproval =
            ArbitrageExecutor.Approval({itemType: 2, token: address(nft), operator: SEAPORT, identifier: tokenId});
        executor.executeAtomic{value: listingPrice}(
            bytes32(uint256(600)),
            ArbitrageExecutor.Call({
                target: SEAPORT,
                value: listingPrice,
                data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, listingOrder, bytes32(0))
            }),
            _emptyFunding(),
            nftApproval,
            ArbitrageExecutor.Call({target: address(new NoopTarget()), value: 0, data: ""}),
            0
        );
        require(nft.ownerOf(tokenId) == address(executor), "setup: executor should own the NFT by now");

        // The one-time setup step: owner approves Seaport to pull WETH from the
        // executor, exactly like a human seller clicking "Approve WETH" once.
        executor.approveToken(WETH9, SEAPORT, type(uint256).max);

        address feeRecipient = address(0xFEE1);
        uint256 bidAmount = 1 ether;
        uint256 feeCut = (bidAmount * 25) / 1000;
        uint256 netAmount = bidAmount - feeCut;

        vm.deal(sellerB, bidAmount);
        vm.prank(sellerB);
        weth.deposit{value: bidAmount}();
        vm.prank(sellerB);
        weth.approve(SEAPORT, bidAmount);

        OrderComponents memory bid = _buildBidOrderComponents(sellerB, bidAmount, address(nft), tokenId, feeCut, feeRecipient, 2);
        SeaportOrder memory bidOrder =
            SeaportOrder({parameters: _toOrderParameters(bid), signature: _signOrder(bid, SELLER_B_PK)});

        executor.executeAtomic(
            bytes32(uint256(601)),
            ArbitrageExecutor.Call({target: address(new NoopTarget()), value: 0, data: ""}),
            _emptyFunding(),
            ArbitrageExecutor.Approval({itemType: 2, token: address(nft), operator: SEAPORT, identifier: tokenId}),
            ArbitrageExecutor.Call({
                target: SEAPORT,
                value: 0,
                data: abi.encodeWithSelector(ISeaport.fulfillOrder.selector, bidOrder, bytes32(0))
            }),
            0
        );

        require(nft.ownerOf(tokenId) == sellerB, "sellerB did not end up with the NFT");
        require(weth.balanceOf(feeRecipient) == feeCut, "fee recipient did not receive the fee cut");
        require(weth.balanceOf(address(executor)) == 0, "executor should not retain WETH");
        require(
            weth.balanceOf(address(this)) == ownerWethBefore + netAmount,
            "owner did not receive net proceeds via auto WETH payout"
        );
    }
}
