package evm

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/keystore"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/term"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/parse"
)

type Config struct {
	RPCURL            string        `envconfig:"RPC_URL"                      required:"true"`
	WalletAddress     string        `envconfig:"WALLET_ADDRESS"               required:"true"`
	GasMultiplier     float64       `default:"1.20"                           envconfig:"GAS_LIMIT_MULTIPLIER"`
	MaxFeeWei         *big.Int      `envconfig:"MAX_FEE_PER_GAS_WEI"`
	MaxPriorityWei    *big.Int      `envconfig:"MAX_PRIORITY_FEE_PER_GAS_WEI"`
	MinBalanceWei     *big.Int      `default:"0"                              envconfig:"MIN_BALANCE_WEI"`
	BuilderTip        int64         `default:"0"                              envconfig:"BUILDER_TIP"`
	WaitReceipt       bool          `default:"false"                          envconfig:"WAIT_FOR_RECEIPT"`
	ReceiptTimeout    time.Duration `default:"10s"                            envconfig:"RECEIPT_TIMEOUT"`
	ExecutorAddress   string        `envconfig:"EXECUTOR_ADDRESS"`
	ConduitController string        `envconfig:"CONDUIT_CONTROLLER"           required:"true"`
	OpenSeaConduitKey string        `envconfig:"OPENSEA_CONDUIT_KEY"          required:"true"`
	AddressOperator   string        `envconfig:"ADDRESS_OPERATOR"             required:"true"`
	DryRun            bool          `default:"true"                           envconfig:"DRY_RUN"`
}

type Client struct {
	RPC               *ethclient.Client
	ks                *keystore.KeyStore
	account           accounts.Account
	walletAddress     common.Address
	executorAddress   common.Address
	conduitController common.Address
	openSeaConduitKey [32]byte
	AddressOperator   common.Address
	chainID           *big.Int
	mu                sync.Mutex
	minBalanceWei     *big.Int
	BuilderTip        int64
	gasMultiplier     float64
	maxPriorityWei    *big.Int
	maxFeeWei         *big.Int
	waitReceipt       bool
	receiptTimeout    time.Duration
	controllerABI     abi.ABI
	execABI           abi.ABI
	dryRun            bool
}

type CallABI struct {
	Target common.Address
	Value  *big.Int
	Data   []byte
}
type FundingABI struct {
	Token   common.Address
	Amount  *big.Int
	Spender common.Address
}
type ApprovalABI struct {
	ItemType   uint8
	Token      common.Address
	Operator   common.Address
	Identifier *big.Int
}

type RPSData struct {
	bal   *big.Int
	tip   *big.Int
	base  *big.Int
	gas   uint64
	nonce uint64
}

func New(ctx context.Context, cfg Config) (*Client, error) {
	rpc, err := ethclient.DialContext(ctx, cfg.RPCURL)
	if err != nil {
		return nil, fmt.Errorf("rpc: %w", err)
	}

	chainID, err := rpc.ChainID(ctx)
	if err != nil {
		rpc.Close()

		return nil, fmt.Errorf("chain id: %w", err)
	}

	WalletAddress := common.HexToAddress(cfg.WalletAddress)
	ExecutorAddress := common.HexToAddress(cfg.ExecutorAddress)

	conduitKey, err := parse.ParseBytes32(cfg.OpenSeaConduitKey)
	if err != nil {
		rpc.Close()

		return nil, fmt.Errorf("opensea conduit key: %w", err)
	}

	client := &Client{
		RPC:               rpc,
		walletAddress:     WalletAddress,
		executorAddress:   ExecutorAddress,
		conduitController: common.HexToAddress(cfg.ConduitController),
		openSeaConduitKey: conduitKey,
		AddressOperator:   common.HexToAddress(cfg.AddressOperator),
		chainID:           chainID,
		minBalanceWei:     cfg.MinBalanceWei,
		BuilderTip:        cfg.BuilderTip,
		gasMultiplier:     cfg.GasMultiplier,
		maxPriorityWei:    cfg.MaxPriorityWei,
		maxFeeWei:         cfg.MaxFeeWei,
		waitReceipt:       cfg.WaitReceipt,
		receiptTimeout:    cfg.ReceiptTimeout,
		dryRun:            cfg.DryRun,
	}

	err = client.createABI()
	if err != nil {
		rpc.Close()

		return nil, err
	}

	err = client.openWallet(cfg.WalletAddress)
	if err != nil {
		rpc.Close()

		return nil, fmt.Errorf("openWallet: %w", err)
	}

	log.Info().Msg(fmt.Sprintf("buyer=%s executor=%s", cfg.WalletAddress, ExecutorAddress.Hex()))

	return client, nil
}

func (c *Client) Close() {
	err := c.ks.Lock(c.account.Address)
	if err != nil {
		log.Error().Err(err).Msg("ks.Lock")
	}

	c.RPC.Close()
}

func (c *Client) AddressHex() string {
	return c.walletAddress.Hex()
}

func (c *Client) AddrExecHex() string {
	return c.executorAddress.Hex()
}

func (c *Client) Execute(ctx context.Context,
	txBuy domain.BuyTransaction,
	txSell domain.SellTransaction,
	operID common.Hash,
	builderWei *big.Int,
) (common.Hash, *types.Receipt, error) {
	ctx, span := tracer.Start(ctx, "EVM Execute")
	defer span.End()

	if builderWei == nil {
		builderWei = new(big.Int)
	}

	log.Info().
		Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
		Msg(fmt.Sprintf("EXEC tx to=%s value=%s builder_wei=%s", txBuy.To, txBuy.Value, builderWei))

	if !strings.HasPrefix(txBuy.Data, "0x") || !strings.HasPrefix(txSell.Data, "0x") {
		return common.Hash{}, nil, errors.New("bad tx.data")
	}

	value := new(big.Int).Add(txBuy.Value, txSell.Value)
	if builderWei.Sign() > 0 {
		value.Add(value, builderWei)
	}

	buyTarget := txBuy.To

	sellTarget := txSell.To

	if buyTarget == (common.Address{}) || sellTarget == (common.Address{}) {
		return common.Hash{}, nil, errors.New("transaction target missing")
	}

	operator := sellTarget
	var err error
	if txSell.ConduitKey == c.openSeaConduitKey {
		operator = c.AddressOperator
	} else if txSell.ConduitKey != ([32]byte{}) {
		operator, err = c.conduitFor(ctx, txSell.ConduitKey)
		if err != nil {
			return common.Hash{}, nil, fmt.Errorf("conduit for sell: %w", err)
		}
	}

	buyCall := CallABI{buyTarget, txBuy.Value, common.FromHex(txBuy.Data)}
	funding := FundingABI{common.Address{}, big.NewInt(0), common.Address{}}
	approval := ApprovalABI{txSell.ItemType, txSell.Token, operator, txSell.Identifier}
	sellCall := CallABI{sellTarget, txSell.Value, common.FromHex(txSell.Data)}

	calldata, err := c.execABI.Pack("executeAtomic", operID, buyCall, funding, approval, sellCall, builderWei)
	if err != nil {
		return common.Hash{}, nil, fmt.Errorf("execABI executeAtomic: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	rpsData, err := c.rpsColls(ctx, value, calldata)
	if err != nil {
		return common.Hash{}, nil, fmt.Errorf("rpsColls: %w", err)
	}

	maxFee := new(big.Int).Add(new(big.Int).Mul(rpsData.base, big.NewInt(2)), rpsData.tip)
	if c.maxFeeWei != nil && c.maxFeeWei.Sign() > 0 {
		if maxFee.Cmp(c.maxFeeWei) > 0 {
			return common.Hash{}, nil, fmt.Errorf("max fee %s exceeds MAX_FEE_PER_GAS_WEI %s", maxFee, c.maxFeeWei)
		}
	}

	required := new(big.Int).Mul(new(big.Int).SetUint64(rpsData.gas), maxFee)
	required.Add(required, value)

	if c.minBalanceWei != nil && c.minBalanceWei.Sign() > 0 && rpsData.bal.Cmp(required) < 0 {
		return common.Hash{}, nil,
			fmt.Errorf("balance %s below required amount %s (value + max gas fee)", rpsData.bal, required)
	}

	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   c.chainID,
		Nonce:     rpsData.nonce,
		GasTipCap: rpsData.tip,
		GasFeeCap: maxFee,
		Gas:       rpsData.gas,
		To:        &c.executorAddress,
		Value:     value,
		Data:      calldata,
	})

	signedTx, err := c.sign(ctx, tx)
	if err != nil {
		return common.Hash{}, nil, fmt.Errorf("sign: %w", err)
	}

	if c.dryRun {
		log.Info().
			Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
			Msg("DryRun for condadate")

		return common.Hash{}, nil, nil
	}

	return c.sendTran(ctx, signedTx)
}

//nolint:lll
func (c *Client) ApproveToken(ctx context.Context, token, spender common.Address, amount *big.Int) (common.Hash, error) {
	calldata, err := c.execABI.Pack("approveToken", token, spender, amount)
	if err != nil {
		return common.Hash{}, fmt.Errorf("execABI approveToken: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	rpsData, err := c.rpsColls(ctx, big.NewInt(0), calldata)
	if err != nil {
		return common.Hash{}, fmt.Errorf("rpsColls: %w", err)
	}

	maxFee := new(big.Int).Add(new(big.Int).Mul(rpsData.base, big.NewInt(2)), rpsData.tip)
	if c.maxFeeWei != nil && c.maxFeeWei.Sign() > 0 && maxFee.Cmp(c.maxFeeWei) > 0 {
		return common.Hash{}, fmt.Errorf("max fee %s exceeds MAX_FEE_PER_GAS_WEI %s", maxFee, c.maxFeeWei)
	}

	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   c.chainID,
		Nonce:     rpsData.nonce,
		GasTipCap: rpsData.tip,
		GasFeeCap: maxFee,
		Gas:       rpsData.gas,
		To:        &c.executorAddress,
		Value:     big.NewInt(0),
		Data:      calldata,
	})

	signedTx, err := c.sign(ctx, tx)
	if err != nil {
		return common.Hash{}, fmt.Errorf("sign: %w", err)
	}

	if c.dryRun {
		log.Info().Msg("DryRun for approveToken")

		return common.Hash{}, nil
	}

	hash, _, err := c.sendTran(ctx, signedTx)

	return hash, err
}

func (c *Client) GetBuilderTipWei(profit *big.Int) *big.Int {
	builderWei := new(big.Int)
	if c.BuilderTip > 0 {
		builderWei.Mul(profit, big.NewInt(c.BuilderTip))
		builderWei.Div(builderWei, big.NewInt(100))
	}
	return builderWei
}

func (c *Client) rpsColls(ctx context.Context, value *big.Int, calldata []byte) (RPSData, error) {
	wg := sync.WaitGroup{}

	ctx_child, cancel := context.WithCancel(ctx)
	defer cancel()

	var data RPSData

	errs := domain.Errs{
		{Name: "balanceAt"},
		{Name: "estimateGas"},
		{Name: "suggestGasTipCap"},
		{Name: "headerByNumber"},
		{Name: "pendingNonceAt"},
	}

	wg.Go(func() {
		data.bal, errs[0].Err = c.balanceAt(ctx_child)
		setCancel(errs[0].Err, cancel)
	})

	wg.Go(func() {
		data.gas, errs[1].Err = c.estimateGas(ctx_child, value, calldata)
		setCancel(errs[1].Err, cancel)
	})

	wg.Go(func() {
		data.tip, errs[2].Err = c.suggesGasNipCap(ctx_child)
		setCancel(errs[2].Err, cancel)
	})

	wg.Go(func() {
		data.base, errs[3].Err = c.headerByNumber(ctx_child)
		setCancel(errs[3].Err, cancel)
	})

	data.nonce, errs[4].Err = c.pendingNonceAt(ctx_child)
	setCancel(errs[4].Err, cancel)

	wg.Wait()

	for _, item := range errs {
		if item.Err != nil && !errors.Is(item.Err, context.Canceled) {
			return RPSData{}, fmt.Errorf("%s: %w", item.Name, item.Err)
		}
	}

	if ctx.Err() != nil {
		return RPSData{}, ctx.Err()
	}

	for _, item := range errs {
		if errors.Is(item.Err, context.Canceled) {
			return RPSData{}, fmt.Errorf("%s: %w", item.Name, item.Err)
		}
	}

	return data, nil
}

func (c *Client) balanceAt(ctx context.Context) (*big.Int, error) {
	bal := new(big.Int)
	if c.dryRun {
		return bal, nil
	}

	ctx, span := tracer.Start(ctx, "balanceAt")
	defer span.End()

	var err error
	if c.minBalanceWei.Sign() > 0 {
		bal, err = c.RPC.BalanceAt(ctx, c.walletAddress, nil)
		if err != nil {
			return nil, fmt.Errorf("BalanceAt: %w", err)
		}

		if bal.Cmp(c.minBalanceWei) < 0 {
			return nil, fmt.Errorf("balance %s below MIN_BALANCE_WEI %s", bal, c.minBalanceWei)
		}
	}

	return bal, nil
}

func (c *Client) estimateGas(ctx context.Context, value *big.Int, calldata []byte) (uint64, error) {
	if c.dryRun {
		return uint64(1000000), nil
	}

	ctx, span := tracer.Start(ctx, "estimateGas")
	defer span.End()

	gas, err := c.RPC.EstimateGas(ctx,
		ethereum.CallMsg{From: c.walletAddress, To: &c.executorAddress, Value: value, Data: calldata},
	)
	if err != nil {
		log.Error().Err(err).Msg("EstimateGas")

		return 0, err
	}

	gas = uint64(float64(gas) * c.gasMultiplier)
	if gas == 0 {
		log.Error().Err(err).Msg("zero gas")

		return 0, err
	}

	return gas, nil
}

func (c *Client) suggesGasNipCap(ctx context.Context) (*big.Int, error) {
	ctx, span := tracer.Start(ctx, "suggesGasNipCap")
	defer span.End()

	tip, err := c.RPC.SuggestGasTipCap(ctx)
	if err != nil {
		log.Error().Err(err).Msg("SuggestGasTipCap")

		return nil, err
	}

	if c.maxPriorityWei != nil && c.maxPriorityWei.Sign() > 0 && tip.Cmp(c.maxPriorityWei) > 0 {
		tip = c.maxPriorityWei
	}

	return tip, nil
}

func (c *Client) headerByNumber(ctx context.Context) (*big.Int, error) {
	ctx, span := tracer.Start(ctx, "headerByNumber")
	defer span.End()

	header, err := c.RPC.HeaderByNumber(ctx, nil)
	if err != nil {
		log.Error().Err(err).Msg("HeaderByNumber")

		return nil, err
	}

	base := header.BaseFee
	if base == nil {
		base = big.NewInt(0)
	}

	return base, nil
}

func (c *Client) pendingNonceAt(ctx context.Context) (uint64, error) {
	ctx, span := tracer.Start(ctx, "pendingNonceAt")
	defer span.End()

	nonce, err := c.RPC.PendingNonceAt(ctx, c.walletAddress)
	if err != nil {
		log.Error().Err(err).Msg("PendingNonceAt")

		return 0, err
	}

	return nonce, nil
}

func (c *Client) sendTran(ctx context.Context, signedTx *types.Transaction) (common.Hash, *types.Receipt, error) {
	ctx, span := tracer.Start(ctx, "sendTransaction")
	defer span.End()

	err := c.RPC.SendTransaction(ctx, signedTx)
	if err != nil {
		return common.Hash{}, nil, fmt.Errorf("SendTransaction: %w", err)
	}

	if c.waitReceipt {
		rc, err := c.wait(ctx, signedTx.Hash())
		if err != nil {
			return common.Hash{}, nil, fmt.Errorf("wait receipt: %w", err)
		}

		log.Info().
			Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
			Msg(fmt.Sprintf("receipt tx=%s status=%d block=%d\n", signedTx.Hash().Hex(), rc.Status, rc.BlockNumber))

		return signedTx.Hash(), rc, nil
	}

	return signedTx.Hash(), nil, nil
}

func (c *Client) wait(ctx context.Context, hash common.Hash) (*types.Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, c.receiptTimeout)
	defer cancel()

	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("receipt timeout: %s", hash.Hex())
		case <-t.C:
			receipt, err := c.RPC.TransactionReceipt(ctx, hash)
			if err == nil {
				if receipt.Status != types.ReceiptStatusSuccessful {
					return receipt, fmt.Errorf("transaction reverted: %s", hash.Hex())
				}

				return receipt, nil
			}

			if !errors.Is(err, ethereum.NotFound) {
				return nil, fmt.Errorf("TransactionReceipt: %w", err)
			}
		}
	}
}

func (c *Client) conduitFor(ctx context.Context, key [32]byte) (common.Address, error) {
	ctx, span := tracer.Start(ctx, "conduitFor")
	defer span.End()

	data, err := c.controllerABI.Pack("getConduit", key)
	if err != nil {
		return common.Address{}, fmt.Errorf("pack getConduit call: %w", err)
	}

	result, err := c.RPC.CallContract(ctx, ethereum.CallMsg{To: &c.conduitController, Data: data}, nil)
	if err != nil {
		return common.Address{}, fmt.Errorf("call getConduit: %w", err)
	}

	values, err := c.controllerABI.Unpack("getConduit", result)
	if err != nil {
		return common.Address{}, fmt.Errorf("unpack getConduit result: %w", err)
	}

	if len(values) != 2 {
		return common.Address{}, fmt.Errorf("bad getConduit result: expected 2 values, got %d", len(values))
	}

	addr, ok := values[0].(common.Address)
	if !ok {
		return common.Address{}, errors.New("bad conduit address")
	}

	exists, ok := values[1].(bool)
	if !ok || !exists {
		return common.Address{}, errors.New("conduit not deployed")
	}

	return addr, nil
}

// nolint: lll
const controllerABIJSON = `[{"inputs":[{"internalType":"bytes32","name":"conduitKey","type":"bytes32"}],"name":"getConduit","outputs":[{"internalType":"address","name":"conduit","type":"address"},{"internalType":"bool","name":"exists","type":"bool"}],"stateMutability":"view","type":"function"}]`

// nolint: lll
const execABIJSON = `[{"inputs":[{"internalType":"bytes32","name":"operationId","type":"bytes32"},{"components":[{"internalType":"address","name":"target","type":"address"},{"internalType":"uint256","name":"value","type":"uint256"},{"internalType":"bytes","name":"data","type":"bytes"}],"internalType":"struct ArbitrageExecutor.Call","name":"buy","type":"tuple"},{"components":[{"internalType":"address","name":"token","type":"address"},{"internalType":"uint256","name":"amount","type":"uint256"},{"internalType":"address","name":"spender","type":"address"}],"internalType":"struct ArbitrageExecutor.Funding","name":"funding","type":"tuple"},{"components":[{"internalType":"uint8","name":"itemType","type":"uint8"},{"internalType":"address","name":"token","type":"address"},{"internalType":"address","name":"operator","type":"address"},{"internalType":"uint256","name":"identifier","type":"uint256"}],"internalType":"struct ArbitrageExecutor.Approval","name":"approval","type":"tuple"},{"components":[{"internalType":"address","name":"target","type":"address"},{"internalType":"uint256","name":"value","type":"uint256"},{"internalType":"bytes","name":"data","type":"bytes"}],"internalType":"struct ArbitrageExecutor.Call","name":"sell","type":"tuple"},{"internalType":"uint256","name":"builderTip","type":"uint256"}],"name":"executeAtomic","outputs":[],"stateMutability":"payable","type":"function"},{"inputs":[{"internalType":"address","name":"token","type":"address"},{"internalType":"address","name":"spender","type":"address"},{"internalType":"uint256","name":"amount","type":"uint256"}],"name":"approveToken","outputs":[],"stateMutability":"nonpayable","type":"function"}]`

func (c *Client) createABI() error {
	var err error

	c.controllerABI, err = abi.JSON(strings.NewReader(controllerABIJSON))
	if err != nil {
		return fmt.Errorf("controllerABI: %w", err)
	}

	c.execABI, err = abi.JSON(strings.NewReader(execABIJSON))
	if err != nil {
		return fmt.Errorf("executor abi: %w", err)
	}

	return nil
}

func (c *Client) openWallet(walletAddress string) error {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}

	keyDir := filepath.Join(
		configDir,
		"ethereum-app",
		"keystore",
	)

	c.ks = keystore.NewKeyStore(
		keyDir,
		keystore.StandardScryptN,
		keystore.StandardScryptP,
	)

	accountsList := c.ks.Accounts()
	if len(accountsList) == 0 {
		return errors.New("wallet not found")
	}

	for _, acc := range accountsList {
		if acc.Address.Hex() == walletAddress {
			c.account = acc
		}
	}

	if c.account.Address.Hex() != walletAddress {
		return fmt.Errorf("wallet address %s is not found in key store", walletAddress)
	}

	fmt.Print("Keystore password: ")

	password, err := term.ReadPassword(int(os.Stdin.Fd()))

	fmt.Println()

	if err != nil {
		return fmt.Errorf("ReadPassword: %w", err)
	}

	err = c.ks.Unlock(c.account, string(password))
	if err != nil {
		return fmt.Errorf("failed to unlock/lock wallet: %w", err)
	}

	clear(password)
	return nil
}

func (c *Client) sign(ctx context.Context, tx *types.Transaction) (*types.Transaction, error) {
	_, span := tracer.Start(ctx, "sign tx")
	defer span.End()

	signedTx, err := c.ks.SignTx(
		c.account,
		tx,
		c.chainID,
	)
	if err != nil {
		return nil, fmt.Errorf("SignTxWithPassphrase: %w", err)
	}

	return signedTx, nil
}

func setCancel(err error, cancel context.CancelFunc) {
	if err != nil {
		cancel()
	}
}
