
import java.util.Arrays;
import java.util.Scanner;

public class Main {
    public static void main(String[] args) {


        Scanner in = new Scanner(System.in);
        int t = in.nextInt();
        in.nextLine();

        while (t-->0) {
            String str1 = in.nextLine();
            String str2 = in.nextLine();

            int[] arr = new int[str2.length()];

            int sum = 0;

            for (int i = 0; i < str1.length(); i++) {
                if (i == str2.length()) {
                    break;
                }
                arr[i] = str1.indexOf(str2.charAt(i));
            }

            int res = 0;

            for (int i = 0; i < arr.length - 1; i++) {
                sum = Math.abs(arr[i] - arr[i + 1]);
                res += sum;
            }

            System.out.println(res);

        }

    }
}
