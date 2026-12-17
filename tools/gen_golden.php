<?php
// Usage: php gen_golden.php <path-to-apigwClient.php> > golden.json
// Runs the original PHP client's computeHeader on fixed payloads.
require $argv[1];
use Selcom\ApigwClient\Client;

error_reporting(E_ALL & ~E_WARNING);
$client = new Client("http://example.com", "202cb962ac59075b964b07152d234b70", "81dc9bdb52d04dc20036dbd8313ed055");

$cases = [
  "readme_order" => [
    "vendor"=>"VENDORTILL", "order_id"=>"1218d5Qb", "buyer_email"=>"john@example.com",
    "buyer_name"=>"John Joh", "buyer_phone"=>"255682555555", "amount"=>8000, "currency"=>"TZS",
    "buyer_remarks"=>"None", "merchant_remarks"=>"None", "no_of_items"=>1,
  ],
  "types" => [
    "s"=>"hello world", "i"=>-42, "f"=>8000.5, "fint"=>8000.0, "t"=>true, "fa"=>false,
    "n"=>null, "u"=>"Malipo ya bidhaa – Dar", "amp"=>"a&b=c",
  ],
  "dotted" => [
    "billing.firstname"=>"Asha", "billing.city"=>"Dar es Salaam", "expiry"=>60,
  ],
  "single" => ["order_id"=>"XYZ123444"],
  "empty" => [],
  "webhook" => [
    "transid"=>"7945454515", "order_id"=>"602021152", "reference"=>"856266164161",
    "result"=>"SUCCESS", "resultcode"=>"000", "payment_status"=>"COMPLETED",
  ],
];

$out = [];
foreach ($cases as $name => $data) {
  [$auth, $ts, $digest, $signed] = $client->computeHeader($data);
  $out[$name] = ["auth"=>$auth, "timestamp"=>$ts, "digest"=>$digest, "signed_fields"=>$signed];
  if ($name === "webhook") {
    // Full callback body: signed fields plus unsigned extras, as Selcom sends them.
    $out[$name]["body"] = json_encode($data + ["channel"=>"TIGOPESATZ", "amount"=>10000, "phone"=>"255000000001"]);
  }
}
echo json_encode($out, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE), "\n";
